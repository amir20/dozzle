package imagecheck

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
)

// maxTagPages bounds each half of a listing. Some repositories keep a tag for
// every commit, and ghcr.io starts refusing after some ten pages of 1000.
const maxTagPages = 5

const tagsTimeout = 15 * time.Second

// TagList is the tags of an image's repository, as rankTags orders them.
type TagList struct {
	Tags []string `json:"tags"`
	// Complete is false when the registry has more than were read.
	Complete bool `json:"complete"`
}

// Tags lists the tags of image's repository. labels are the container's, which
// may name the version an image on a tag like latest is.
func (c *Checker) Tags(ctx context.Context, image string, labels map[string]string) (TagList, error) {
	ref, err := ParseReference(image)
	if err != nil {
		return TagList{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, tagsTimeout)
	defer cancel()

	// Docker Hub sends every tag at once unless a page size is asked for.
	if ref.Registry == defaultRegistry {
		tags, complete, err := c.registry.tags(ctx, ref, "", nil)
		return TagList{Tags: rankTags(tags, ref.Tag), Complete: complete}, err
	}

	// ghcr.io lists the oldest first, so the newer tags are read from the current
	// one on, and the older ones after that.
	current := ref.Tag
	if !strings.ContainsAny(current, "0123456789") {
		current = labels[VersionLabel]
	}
	newer, complete := []string(nil), true
	if current != "" {
		// A registry that does not know the tag may refuse. The second half reads
		// from the start either way.
		if newer, complete, err = c.registry.tags(ctx, ref, "?n=1000&last="+url.QueryEscape(current), nil); err != nil {
			newer, complete = nil, true
		}
	}
	seen := make(map[string]bool, len(newer))
	for _, tag := range newer {
		seen[tag] = true
	}
	older, reached, err := c.registry.tags(ctx, ref, "?n=1000", seen)
	if err != nil && len(newer) == 0 {
		return TagList{}, err
	}
	return TagList{Tags: rankTags(append(newer, older...), ref.Tag), Complete: complete && reached && err == nil}, nil
}

var (
	versionInTag = regexp.MustCompile(`\d+(\.\d+)*`)
	plainVersion = regexp.MustCompile(`^v?\d+(\.\d+)*$`)
	dateTag      = regexp.MustCompile(`^v?\d{8}`)
)

// rankTags orders tags to offer someone on current, newest version first. The ones
// written like it lead, so 1.28-alpine is offered 1.31-alpine before the rest; from
// a tag with no version, such as latest, plain versions lead. A date such as alpine's
// 20250108 is a snapshot and not newer than 3.22, so it follows the versions, unless
// current is a date too.
func rankTags(tags []string, current string) []string {
	shape := func(tag string) string { return versionInTag.ReplaceAllString(tag, "0") }
	like := shape(current)
	leads := func(tag string) bool { return shape(tag) == like }
	if !versionInTag.MatchString(current) {
		leads = plainVersion.MatchString
	}
	first, rest := make([]string, 0, len(tags)), []string{}
	for _, tag := range tags {
		if leads(tag) {
			first = append(first, tag)
		} else {
			rest = append(rest, tag)
		}
	}
	dated := dateTag.MatchString(current)
	group := func(tag string) int {
		if dateTag.MatchString(tag) == dated {
			return 0
		}
		return 1
	}
	newestFirst := func(a, b string) int { return cmp.Or(group(a)-group(b), compareVersions(b, a)) }
	slices.SortFunc(first, newestFirst)
	slices.SortFunc(rest, newestFirst)
	return append(first, rest...)
}

// compareVersions orders text with its numbers read as numbers, so 1.9 < 1.10.
func compareVersions(a, b string) int {
	digits := func(s string) int { return len(s) - len(strings.TrimLeft(s, "0123456789")) }
	for a != "" && b != "" {
		na, nb := digits(a), digits(b)
		if na == 0 || nb == 0 {
			if a[0] != b[0] {
				return cmp.Compare(a[0], b[0])
			}
			a, b = a[1:], b[1:]
			continue
		}
		// Compared by length first, since a date or a hash can overflow an int.
		x, y := strings.TrimLeft(a[:na], "0"), strings.TrimLeft(b[:nb], "0")
		if c := cmp.Or(cmp.Compare(len(x), len(y)), cmp.Compare(x, y)); c != 0 {
			return c
		}
		a, b = a[na:], b[nb:]
	}
	return cmp.Compare(len(a), len(b))
}

// tags reads pages until the last one, or one that holds a tag in seen, and
// reports whether it got there. Tags in seen are left out.
func (r *Registry) tags(ctx context.Context, ref Reference, query string, seen map[string]bool) ([]string, bool, error) {
	tags := []string{}
	next := "/v2/" + ref.Repository + "/tags/list" + query
	for page := range maxTagPages {
		found, link, err := r.tagPage(ctx, ref, ref.scheme()+"://"+ref.host()+next)
		if err != nil {
			if page == 0 {
				return nil, false, err
			}
			log.Debug().Err(err).Str("repository", ref.Repository).Int("tags", len(tags)).Msg("image tags: listing cut short")
			return tags, false, nil
		}
		overlaps := false
		for _, tag := range found {
			if seen[tag] {
				overlaps = true
			} else {
				tags = append(tags, tag)
			}
		}
		if next = nextPage(link); next == "" || overlaps {
			return tags, true, nil
		}
	}
	return tags, false, nil
}

func (r *Registry) tagPage(ctx context.Context, ref Reference, target string) ([]string, string, error) {
	resp, err := r.send(ctx, ref, http.MethodGet, target, "application/json")
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if err := statusError(resp, ref); err != nil {
		return nil, "", err
	}
	var body struct {
		Tags []string `json:"tags"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxDocumentSize)).Decode(&body); err != nil {
		return nil, "", fmt.Errorf("invalid tag list for %s: %w", ref.Repository, err)
	}
	return body.Tags, strings.Join(resp.Header.Values("Link"), ", "), nil
}

// nextPage is the path and query of a `</v2/...>; rel="next"` header. The host
// is left out on purpose: the next request carries the login, so it only ever
// goes to the image's own registry.
func nextPage(link string) string {
	for link != "" {
		start := strings.IndexByte(link, '<')
		if start < 0 {
			return ""
		}
		target, afterTarget, found := strings.Cut(link[start+1:], ">")
		if !found {
			return ""
		}
		params, remaining := cutOutsideQuotes(afterTarget, ',')
		link = remaining
		if !hasRelNext(params) {
			continue
		}
		u, err := url.Parse(target)
		if err != nil || !strings.HasPrefix(u.Path, "/v2/") {
			return ""
		}
		return u.RequestURI()
	}
	return ""
}

func hasRelNext(params string) bool {
	for params != "" {
		param, rest := cutOutsideQuotes(params, ';')
		params = rest
		key, val, ok := strings.Cut(strings.TrimSpace(param), "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(key), "rel") {
			continue
		}
		val = strings.Trim(strings.TrimSpace(val), `"`)
		if slices.ContainsFunc(strings.Fields(val), func(token string) bool {
			return strings.EqualFold(token, "next")
		}) {
			return true
		}
	}
	return false
}

func cutOutsideQuotes(s string, sep byte) (before, after string) {
	inQuotes := false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			if inQuotes {
				i++
			}
		case '"':
			inQuotes = !inQuotes
		case sep:
			if !inQuotes {
				return s[:i], s[i+1:]
			}
		}
	}
	return s, ""
}
