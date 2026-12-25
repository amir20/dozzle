package web

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/amir20/dozzle/internal/analytics"
	"github.com/amir20/dozzle/internal/auth"
	"github.com/amir20/dozzle/internal/container"
	"github.com/rs/zerolog/log"
	"golang.org/x/sync/errgroup"
)

// containerLogs is the whole log (or the view's time range) of any number of
// containers in one response, each named as `container=<host>/<id>` and filtered
// the way the log viewer filters. `format=zip` is the download: one file per container.
// `format=jsonl` is LogEvents as JSON lines, each carrying its container id in `c`.
// With paging params (from, to, min, ...) it is the log viewer's page of older or
// newer lines, every container's merged by time. Without them it is the SQL view's
// table: the whole log, JSON lines only. Otherwise it is plain text for the copy
// button, each container under a `── name ──` header when there is more than one.
// A container that is gone (a view keeps showing one the store has dropped) is
// left out; only a request where none is found is a 404.
func (h *handler) containerLogs(w http.ResponseWriter, r *http.Request) {
	// POST with a form body, so a view of hundreds of containers never meets a
	// proxy's URL length limit. ParseForm caps the body at 10MB.
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	q := r.Form
	format := q.Get("format")
	zipped := format == "zip"

	if zipped && h.config.Authorization.Provider != NONE && !auth.UserFromContext(r.Context()).Roles.Has(auth.Download) {
		log.Warn().Msg("user is not permitted to download logs from container")
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return
	}

	stdTypes := parseStdTypes(q)
	if stdTypes == 0 {
		http.Error(w, "stdout or stderr is required", http.StatusBadRequest)
		return
	}

	filter, err := parseLogFilter(q)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	win, err := parseFetchWindow(q)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	to := win.to
	if to.IsZero() {
		to = time.Now()
	}

	// Every container is found before anything is written, so a bad request is a
	// 4xx rather than a response that stops halfway.
	services, status, err := h.findContainers(q["container"], h.resolveLabels(r))
	if err != nil {
		http.Error(w, err.Error(), status)
		return
	}

	if zipped {
		analytics.Count("logs.download")
		writeLogsZip(w, r, services, win.from, to, stdTypes, filter, copyHeaders(services, h.hostService.Hosts))
		return
	}

	if format == "jsonl" && win.windowed {
		analytics.Count("logs.older")
		events, err := fetchWindowedLogsMerged(r.Context(), services, win, filter, stdTypes)
		if err != nil {
			log.Error().Err(err).Msg("error fetching logs")
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/x-jsonl; charset=UTF-8")
		writer, done := compressedWriter(w, r)
		defer done()
		encoder := json.NewEncoder(writer)
		for _, event := range events {
			if err := encoder.Encode(event); err != nil {
				log.Error().Err(err).Msg("error encoding log event")
				return
			}
		}
		return
	}

	if format == "jsonl" {
		w.Header().Set("Content-Type", "application/x-jsonl; charset=UTF-8")
		writer, done := compressedWriter(w, r)
		defer done()
		writeLogsJSON(writer, r, services, win.from, to, stdTypes, filter)
		return
	}

	analytics.Count("logs.copy")
	w.Header().Set("Content-Type", "text/plain; charset=UTF-8")
	writer, done := compressedWriter(w, r)
	defer done()
	writeLogsText(writer, r, services, win.from, to, stdTypes, filter, copyHeaders(services, h.hostService.Hosts))
}

// containerRef is one `<host>/<id>` a request names.
type containerRef struct{ host, id string }

// parseContainerRefs splits `<host>/<id>` pairs, keeping their order and dropping
// repeats, so naming one container many times never reads it many times. Neither host
// ids nor container ids (k8s ids are `ns:pod:container`) can hold a `/`, so the
// first one splits them.
func parseContainerRefs(values []string) ([]containerRef, error) {
	if len(values) == 0 {
		return nil, fmt.Errorf("at least one container is required")
	}
	refs := make([]containerRef, 0, len(values))
	seen := make(map[containerRef]struct{}, len(values))
	for _, value := range values {
		host, id, ok := strings.Cut(value, "/")
		if !ok || host == "" || id == "" {
			return nil, fmt.Errorf("container must be <host>/<id>: %q", value)
		}
		ref := containerRef{host, id}
		if _, ok := seen[ref]; ok {
			continue
		}
		seen[ref] = struct{}{}
		refs = append(refs, ref)
	}
	return refs, nil
}

// findContainers resolves `<host>/<id>` pairs straight from each host's container
// store. A container the store no longer has is skipped, so one removed container
// does not fail the rest of a merged view.
func (h *handler) findContainers(values []string, labels container.ContainerLabels) ([]*container.ContainerService, int, error) {
	refs, err := parseContainerRefs(values)
	if err != nil {
		return nil, http.StatusBadRequest, err
	}
	services, err := h.resolveContainers(refs, labels, nil)
	if err != nil {
		return nil, http.StatusNotFound, err
	}
	if len(services) == 0 {
		return nil, http.StatusNotFound, container.ErrContainerNotFound
	}
	return services, 0, nil
}

// resolveConcurrency bounds the lookups one request runs at once. For an agent
// host each one is a gRPC round-trip.
const resolveConcurrency = 8

// resolveContainers finds each ref in its host's store, several at a time so one
// slow host does not hold up the rest, and returns those found in request order.
// The lookup is also the ACL check. A container that is gone, or outside the
// user's labels, is skipped; the first other error is returned along with every
// container that did resolve. found, when set, is called from the lookup's
// goroutine as soon as its container resolves.
func (h *handler) resolveContainers(refs []containerRef, labels container.ContainerLabels, found func(*container.ContainerService)) ([]*container.ContainerService, error) {
	services := make([]*container.ContainerService, len(refs))
	errs := make([]error, len(refs))
	var group errgroup.Group
	group.SetLimit(resolveConcurrency)
	for i, ref := range refs {
		group.Go(func() error {
			service, err := h.hostService.FindContainer(ref.host, ref.id, labels)
			if err != nil {
				errs[i] = err
				return nil
			}
			services[i] = service
			if found != nil {
				found(service)
			}
			return nil
		})
	}
	group.Wait()

	var firstErr error
	for i, err := range errs {
		if errors.Is(err, container.ErrContainerNotFound) {
			log.Debug().Str("host", refs[i].host).Str("id", refs[i].id).Msg("skipping a container that is gone")
		} else if err != nil {
			log.Error().Err(err).Str("host", refs[i].host).Str("id", refs[i].id).Msg("error while finding container")
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return slices.DeleteFunc(services, func(s *container.ContainerService) bool { return s == nil }), firstErr
}

// writeLogsJSON writes each container's JSON events as JSON lines, one container
// after another in request order. The SQL view builds its table with `unnest(m)`,
// which needs every `m` to be an object, so nothing else is sent. The response has started, so a container that fails is
// logged and skipped rather than cutting the table short.
func writeLogsJSON(w io.Writer, r *http.Request, services []*container.ContainerService, from, to time.Time, stdTypes container.StdType, filter logFilter) {
	encoder := json.NewEncoder(w)
	for _, service := range services {
		// The client went away; the rest would only log one error each.
		if r.Context().Err() != nil {
			return
		}
		events, err := service.LogsBetweenDates(r.Context(), from, to, stdTypes)
		if err != nil {
			log.Error().Err(err).Str("container", service.Container.ID).Msg("error fetching logs")
			continue
		}
		for event := range events {
			// Grouped events carry a []string message, so filtering on "not a
			// string" would let arrays through and break struct inference for
			// the SQL view's unnest(m).
			if event.Type == container.LogTypeComplex && filter.keeps(event) {
				if err := encoder.Encode(event); err != nil {
					log.Error().Err(err).Msg("error encoding log event")
				}
			}
		}
	}
}

// writeLogsText writes each container's lines as the single-container text fetch
// does, one container at a time so a big stack holds one log stream open.
func writeLogsText(w io.Writer, r *http.Request, services []*container.ContainerService, from, to time.Time, stdTypes container.StdType, filter logFilter, headers []string) {
	for i, service := range services {
		// The client went away; the rest would only log one error each.
		if r.Context().Err() != nil {
			return
		}
		if len(services) > 1 {
			if i > 0 {
				fmt.Fprint(w, "\n")
			}
			fmt.Fprintf(w, "── %s ──\n", headers[i])
		}
		if err := writeContainerText(w, r, service, from, to, stdTypes, filter); err != nil {
			// The response has started, so the failure goes into the text itself
			// rather than leaving a block silently empty.
			log.Error().Err(err).Str("container", service.Container.ID).Msg("error fetching logs")
			fmt.Fprintf(w, "error: %v\n", err)
		}
	}
}

// writeContainerText writes one container's lines. With nothing to filter on, the
// raw stream is copied a line at a time without parsing, which is several times
// faster on a big log. A search or a level filter needs each line parsed.
func writeContainerText(w io.Writer, r *http.Request, service *container.ContainerService, from, to time.Time, stdTypes container.StdType, filter logFilter) error {
	if !filter.empty() {
		events, err := service.LogsBetweenDates(r.Context(), from, to, stdTypes)
		if err != nil {
			return err
		}
		for event := range events {
			if filter.keeps(event) {
				// PlainText expands a grouped event into its fragment lines, which
				// RawMessage (empty for a group) would drop.
				fmt.Fprintf(w, "%s\n", event.PlainText())
			}
		}
		return nil
	}
	reader, err := service.RawLogs(r.Context(), from, to, stdTypes)
	if err != nil {
		return err
	}
	defer reader.Close()
	return writeRawText(w, reader)
}

// writeRawText copies a raw log stream as copy text: the engine's timestamp in
// front of each line is dropped and ANSI escapes are stripped. Unlike the parsed
// path it keeps a logfmt or `prefix {json}` line as the app printed it, rather
// than re-encoded as JSON.
func writeRawText(w io.Writer, r io.Reader) error {
	br := bufio.NewReaderSize(r, 64*1024)
	var long []byte
	for {
		chunk, err := br.ReadSlice('\n')
		if err == bufio.ErrBufferFull {
			// A line longer than the buffer is gathered, but only up to the cap
			// the parsed path clips at; past it the rest is read and dropped, so a
			// TTY that never writes a newline cannot grow this without bound.
			if len(long) <= container.MaxLogLineBytes {
				long = append(long, chunk...)
			}
			continue
		}
		line := chunk
		if long != nil {
			if len(long) <= container.MaxLogLineBytes {
				line = append(long, chunk...)
			} else if bytes.HasSuffix(chunk, []byte("\n")) {
				line = append(long, '\n')
			} else {
				line = long
			}
			long = nil
		}
		if len(line) > 0 {
			if _, werr := io.WriteString(w, rawCopyLine(line)); werr != nil {
				return werr
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// rawCopyLine turns `2026-10-12T10:00:00.000000000Z message\n` into `message\n`.
func rawCopyLine(line []byte) string {
	text := string(line)
	if i := strings.IndexByte(text, ' '); i >= 20 && text[4] == '-' && text[10] == 'T' {
		text = text[i+1:]
	}
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return container.StripANSI(container.TruncateLogLine(text))
}

// copyHeaders names each container in a copy: its name, plus its host's name when
// another container in the same copy shares the name (the same service on two
// hosts). Asking for host names reaches every agent, so it only happens on a clash.
func copyHeaders(services []*container.ContainerService, hosts func() []container.Host) []string {
	counts := make(map[string]int, len(services))
	for _, service := range services {
		counts[service.Container.Name]++
	}
	headers := make([]string, len(services))
	var hostNames map[string]string
	for i, service := range services {
		c := service.Container
		headers[i] = c.Name
		if counts[c.Name] < 2 {
			continue
		}
		if hostNames == nil {
			hostNames = make(map[string]string)
			for _, host := range hosts() {
				hostNames[host.ID] = host.Name
			}
		}
		name := hostNames[c.Host]
		if name == "" {
			name = c.Host
		}
		headers[i] = fmt.Sprintf("%s (%s)", c.Name, name)
	}
	return headers
}

// writeLogsZip is the download: one timestamped .log file per container. With no
// search or level filter it copies the raw stream, which is faster than parsing it.
func writeLogsZip(w http.ResponseWriter, r *http.Request, services []*container.ContainerService, from, to time.Time, stdTypes container.StdType, filter logFilter, names []string) {
	now := time.Now()
	nowFmt := now.Format("2006-01-02T15-04-05")

	zipName := "container-logs"
	if name := sanitizeFileName(r.Form.Get("name")); name != "" {
		zipName = name
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%s-%s.zip", zipName, nowFmt))
	w.Header().Set("Content-Type", "application/zip")

	zw := zip.NewWriter(w)
	defer zw.Close()

	filtered := !filter.empty()
	entryCounts := make(map[string]int, len(services))

	// The response has started, so errors from here on cannot change its status. A
	// container whose logs cannot be read does not stop the others; a failed write
	// ends the zip.
	//
	// goOn puts the error in the container's file, as in a copy: without it a log cut
	// short looks whole, and one that did not open looks empty. It reports whether the
	// zip can still be written.
	goOn := func(f io.Writer, err error) bool {
		if r.Context().Err() != nil {
			return false
		}
		_, err = fmt.Fprintf(f, "\nerror: %v\n", err)
		return err == nil
	}
	for i, service := range services {
		id := service.Container.ID
		// Container and host names can carry path separators or "..".
		// Entry names must stay a plain file name.
		baseName := sanitizeFileName(names[i])
		if baseName == "" {
			baseName = sanitizeFileName(id)
		}
		stem := fmt.Sprintf("%s-%s", baseName, nowFmt)
		// Count case-insensitively for extraction on case-insensitive filesystems.
		key := strings.ToLower(stem)
		entryCounts[key]++
		if count := entryCounts[key]; count > 1 {
			stem = fmt.Sprintf("%s-%d", stem, count)
		}
		f, err := zw.CreateHeader(&zip.FileHeader{
			Name:     stem + ".log",
			Modified: now,
			Method:   zip.Deflate,
		})
		if err != nil {
			log.Error().Err(err).Msgf("error creating zip entry for container %s", id)
			return
		}

		if !filtered {
			reader, err := service.RawLogs(r.Context(), from, to, stdTypes)
			if err == nil {
				_, err = io.Copy(f, reader)
				reader.Close()
			}
			if err != nil {
				log.Error().Err(err).Msgf("error copying logs for container %s", id)
				if !goOn(f, err) {
					return
				}
			}
			continue
		}

		events, err := service.LogsBetweenDates(r.Context(), from, to, stdTypes)
		if err != nil {
			log.Error().Err(err).Msgf("error getting logs for container %s", id)
			if !goOn(f, err) {
				return
			}
			continue
		}
		for event := range events {
			if !filter.keeps(event) {
				continue
			}
			timestamp := time.UnixMilli(event.Timestamp).UTC().Format(time.RFC3339Nano)
			if event.Type == container.LogTypeGroup {
				if fragments, ok := event.Message.([]container.LogFragment); ok {
					for _, fragment := range fragments {
						// The regex filter marks matches inside grouped fragments for
						// highlighting; strip them so they don't leak into the file.
						if _, err := fmt.Fprintf(f, "%s %s\n", timestamp, container.StripHighlightMarkers(fragment.Message)); err != nil {
							log.Error().Err(err).Msgf("error writing log for container %s", id)
							return
						}
					}
				}
				continue
			}
			if _, err := fmt.Fprintf(f, "%s %s\n", timestamp, event.RawMessage); err != nil {
				log.Error().Err(err).Msgf("error writing log for container %s", id)
				return
			}
		}
	}
}

// sanitizeFileName keeps alphanumerics, hyphens, underscores and dots, replacing
// everything else with a hyphen, and trims leading dots so the result is never
// "." / ".." or a hidden file.
func sanitizeFileName(name string) string {
	sanitized := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			return r
		}
		return '-'
	}, name)
	return strings.TrimLeft(sanitized, ".")
}
