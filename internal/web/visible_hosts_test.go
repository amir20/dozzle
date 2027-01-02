package web

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"github.com/amir20/dozzle/internal/auth"
	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/hostservice"
	"github.com/amir20/dozzle/internal/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// twoHosts has the dev container on dev-host and the prod one on prod-host.
type twoHosts struct {
	HostService
	agentService
	down    string // id of a host that can't be listed
	started bool   // a dev container was started on prod-host
	pending bool   // a dev container has no host yet
	extra   []container.Container
	// how long every list takes
	listDelay time.Duration
	events    chan<- container.ContainerEvent
	updates   chan<- container.Host
}

func (s *twoHosts) Hosts() []container.Host {
	// Available even while down: a Docker host answers this from memory.
	return []container.Host{{ID: "dev-host", Name: "dev-box", Available: true}, {ID: "prod-host", Name: "prod-box", Available: true}}
}

func (s *twoHosts) CanAddAgents() bool { return true }

func (s *twoHosts) AgentHostID(endpoint string) string {
	return map[string]string{"10.0.0.1:7007": "dev-host", "10.0.0.2:7007": "prod-host"}[endpoint]
}

func (s *twoHosts) ListAllContainers(labels container.ContainerLabels) ([]container.Container, []error) {
	time.Sleep(s.listDelay)
	var containers []container.Container
	var errs []error
	if s.pending {
		containers = append(containers, container.Container{ID: "pending", Name: "pending"})
	}
	for _, host := range s.Hosts() {
		if s.down == host.ID {
			host.Available = false
			errs = append(errs, &hostservice.HostUnavailableError{Host: host, Err: context.DeadlineExceeded})
			continue
		}
		list, _ := s.ListContainersForHost(host.ID, labels)
		containers = append(containers, list...)
	}
	return append(containers, s.extra...), errs
}

func (s *twoHosts) ListContainersForHost(host string, labels container.ContainerLabels) ([]container.Container, error) {
	var containers []container.Container
	if host != "prod-host" {
		containers = append(containers, container.Container{ID: "dev123", Host: host, Name: "dev"})
	} else if !labels.Exists() {
		containers = append(containers, container.Container{ID: "prod456", Host: host, Name: "prod"})
	}
	if host == "prod-host" && s.started {
		containers = append(containers, container.Container{ID: "new789", Host: host, Name: "new"})
	}
	return containers, nil
}

func (s *twoHosts) SubscribeEventsAndStats(_ context.Context, events chan<- container.ContainerEvent, _ chan<- container.ContainerStat) {
	s.events = events
}

func (s *twoHosts) SubscribeAvailableHosts(_ context.Context, hosts chan<- container.Host) {
	s.updates = hosts
}

func (s *twoHosts) ClientServices(bool) []container.ClientService { return nil }

func twoHostsHandler(hosts *twoHosts, config Config) *handler {
	config.Base = "/"
	config.NoAnalytics = true
	config.Authorization.Provider = SIMPLE
	h := &handler{
		hostService: &cloudLinkedService{HostService: hosts},
		content:     fstest.MapFS{"index.html": {Data: []byte(`<script type="application/json">{{ marshal .Config }}</script>`)}},
		config:      &config,
	}
	// Already started, so a stream does not leave the shared ticker running.
	h.hostMetricsOnce.Do(func() { h.hostMetricsSubs = map[chan []hostMetricsEvent]struct{}{} })
	return h
}

func pageHosts(t *testing.T, h *handler, user auth.User) []string {
	t.Helper()
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	h.executeTemplate(rr, req.WithContext(auth.WithUser(req.Context(), user)))
	require.Equal(t, http.StatusOK, rr.Code)

	body := strings.TrimSuffix(strings.TrimPrefix(rr.Body.String(), `<script type="application/json">`), "</script>")
	var page struct{ Hosts []container.Host }
	require.NoError(t, json.Unmarshal([]byte(body), &page))
	var names []string
	for _, host := range page.Hosts {
		names = append(names, host.Name)
	}
	return names
}

// openStream connects user to the event stream. The returned function gives what was
// written since it was last called.
func openStream(t *testing.T, h *handler, user auth.User) (read func() string) {
	ctx, cancel := context.WithCancel(auth.WithUser(t.Context(), user))
	rr := httptest.NewRecorder()
	go h.streamEvents(rr, httptest.NewRequest(http.MethodGet, "/api/events/stream", nil).WithContext(ctx))
	t.Cleanup(func() {
		cancel()
		time.Sleep(time.Second)
	})
	seen := 0
	return func() string {
		synctest.Wait()
		body := rr.Body.String()[seen:]
		seen += len(body)
		return body
	}
}

var (
	devUser = auth.User{ContainerLabels: devLabels}
	admin   = auth.User{}
)

func Test_index_lists_only_hosts_a_filtered_user_can_see(t *testing.T) {
	h := twoHostsHandler(&twoHosts{}, Config{})
	assert.Equal(t, []string{"dev-box"}, pageHosts(t, h, devUser))
	assert.Equal(t, []string{"dev-box", "prod-box"}, pageHosts(t, h, admin))

	// The global filter applies to everyone, so an empty host still shows there.
	h = twoHostsHandler(&twoHosts{}, Config{Labels: devLabels})
	assert.Equal(t, []string{"dev-box", "prod-box"}, pageHosts(t, h, admin))
}

func Test_index_carries_the_containers_the_user_can_see(t *testing.T) {
	type page struct{ Containers *[]map[string]any }
	open := func(t *testing.T, h *handler, user auth.User) (page, string) {
		t.Helper()
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		h.executeTemplate(rr, req.WithContext(auth.WithUser(req.Context(), user)))
		body := rr.Body.String()
		var p page
		require.NoError(t, json.Unmarshal([]byte(strings.TrimSuffix(strings.TrimPrefix(body, `<script type="application/json">`), "</script>")), &p))
		return p, body
	}
	names := func(p page) (names []any) {
		for _, c := range *p.Containers {
			names = append(names, c["name"])
		}
		return names
	}

	p, _ := open(t, twoHostsHandler(&twoHosts{}, Config{}), admin)
	assert.Equal(t, []any{"dev", "prod"}, names(p))
	p, body := open(t, twoHostsHandler(&twoHosts{}, Config{}), devUser)
	assert.Equal(t, []any{"dev"}, names(p))
	assert.NotContains(t, body, "prod456")

	stats := utils.NewRingBuffer[container.ContainerStat](1)
	p, body = open(t, twoHostsHandler(&twoHosts{extra: []container.Container{
		{ID: "extra", Name: "extra", Host: "dev-host", Stats: stats, Labels: map[string]string{"note": "</script><script>alert(1)</script>"}},
	}}, Config{}), admin)
	assert.Equal(t, 1, strings.Count(body, "</script>"), "a label must not end the script tag")
	assert.Equal(t, "</script><script>alert(1)</script>", (*p.Containers)[2]["labels"].(map[string]any)["note"])
	assert.NotContains(t, (*p.Containers)[2], "stats")

	for name, h := range map[string]*handler{
		"a host is down": twoHostsHandler(&twoHosts{down: "prod-host"}, Config{}),
		"too many":       twoHostsHandler(&twoHosts{extra: make([]container.Container, maxPageContainers)}, Config{}),
		"k8s":            twoHostsHandler(&twoHosts{}, Config{Mode: "k8s"}),
	} {
		p, _ := open(t, h, admin)
		assert.Nil(t, p.Containers, name)
	}

	// The login page is for anyone.
	h := twoHostsHandler(&twoHosts{}, Config{})
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.URL.Path = "login"
	h.executeTemplate(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)
	assert.NotContains(t, rr.Body.String(), "containers")
}

func Test_index_does_not_wait_for_a_slow_container_list(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := twoHostsHandler(&twoHosts{listDelay: 5 * time.Second}, Config{})
		start := time.Now()
		assert.Equal(t, []string{"dev-box", "prod-box"}, pageHosts(t, h, admin))
		assert.Equal(t, pageListWait, time.Since(start))
		time.Sleep(5 * time.Second) // the list still ends
	})
}

func Test_index_is_gzipped_for_a_browser_that_takes_it(t *testing.T) {
	h := twoHostsHandler(&twoHosts{}, Config{})
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate")
	h.executeTemplate(rr, req.WithContext(auth.WithUser(req.Context(), admin)))
	assert.Equal(t, "gzip", rr.Header().Get("Content-Encoding"))
	gr, err := gzip.NewReader(rr.Body)
	require.NoError(t, err)
	body, err := io.ReadAll(gr)
	require.NoError(t, err)
	assert.Contains(t, string(body), "dev123")
}

func Test_index_keeps_a_filtered_users_host_while_it_is_down(t *testing.T) {
	hosts := &twoHosts{}
	h := twoHostsHandler(hosts, Config{})
	pageHosts(t, h, devUser)

	hosts.down = "dev-host"
	assert.Equal(t, []string{"dev-box"}, pageHosts(t, h, devUser))
	assert.Equal(t, []string{"dev-box"}, pageHosts(t, h, devUser), "still down")
	hosts.down = "prod-host"
	assert.Equal(t, []string{"dev-box"}, pageHosts(t, h, devUser), "a host they never saw stays hidden")
}

func Test_streamEvents_withholds_hosts_a_filtered_user_cannot_see(t *testing.T) {
	for _, hosts := range []twoHosts{{}, {down: "prod-host"}, {pending: true}} {
		for _, user := range []auth.User{devUser, admin} {
			synctest.Test(t, func(t *testing.T) {
				hosts := hosts
				h := twoHostsHandler(&hosts, Config{})
				read := openStream(t, h, user)
				out := read()
				for _, host := range append(hosts.Hosts(), container.Host{ID: "dev-host-2", Name: "dev-box-back", ReplacesID: "dev-host"}) {
					hosts.updates <- host
				}
				for ch := range h.hostMetricsSubs {
					ch <- []hostMetricsEvent{{ID: "dev-host", DiskTotal: 111}, {ID: "prod-host", DiskTotal: 222}}
				}
				out += read()

				assert.Contains(t, out, "dev-box")
				assert.Contains(t, out, "dev-box-back", "an agent that came back with a new id")
				assert.Contains(t, out, `"diskTotal":111`)
				isAdmin := !user.ContainerLabels.Exists()
				assert.Equal(t, isAdmin, strings.Contains(out, "prod-box"))
				assert.Equal(t, isAdmin, strings.Contains(out, `"diskTotal":222`))
			})
		}
	}
}

func Test_streamEvents_sends_a_host_once_a_filtered_user_can_see_it(t *testing.T) {
	for _, event := range []string{"start", "health_status: healthy"} {
		synctest.Test(t, func(t *testing.T) {
			// With the second event the host could not be listed when the stream connected.
			hosts := &twoHosts{}
			if event != "start" {
				hosts.down = "prod-host"
			}
			read := openStream(t, twoHostsHandler(hosts, Config{}), devUser)
			assert.NotContains(t, read(), "prod-box")

			hosts.down, hosts.started = "", true
			hosts.events <- container.ContainerEvent{Name: event, Host: "prod-host", ActorID: "new789"}
			out := read()
			assert.Contains(t, out, "new789")
			assert.Contains(t, out, "prod-box")
			assert.NotContains(t, out, "dev-box", "already sent")
		})
	}
}

func Test_streamEvents_says_a_filtered_users_host_is_down_after_a_reconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hosts := &twoHosts{}
		h := twoHostsHandler(hosts, Config{})
		pageHosts(t, h, devUser)

		hosts.down = "dev-host"
		read := openStream(t, h, devUser)
		out := read()
		assert.Contains(t, out, `"available":false`)
		assert.NotContains(t, out, `"available":true`)
		hosts.updates <- container.Host{ID: "dev-host-2", Name: "dev-box", Available: true, ReplacesID: "dev-host"}
		assert.Contains(t, read(), `"replacesId":"dev-host"`)
	})
}

// A drained swarm node is removed, and its tasks are not the ones it had once it is back.
func Test_streamEvents_lists_a_host_anew_when_it_comes_back(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hosts := &twoHosts{}
		read := openStream(t, twoHostsHandler(hosts, Config{}), admin)
		read()
		hosts.updates <- container.Host{ID: "prod-host", Removed: true}
		assert.Contains(t, read(), `"removed":true`)

		hosts.started = true
		hosts.updates <- container.Host{ID: "prod-host", Name: "prod-box", Available: true}
		// Any sign of life from it: the store has the container already, so no start follows.
		hosts.events <- container.ContainerEvent{Name: "health_status: healthy", Host: "prod-host", ActorID: "new789"}
		assert.Contains(t, read(), `"name":"new"`)
	})
}

func Test_streamEvents_remembers_a_host_that_became_visible_while_open(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hosts := &twoHosts{}
		h := twoHostsHandler(hosts, Config{})
		read := openStream(t, h, devUser)
		read()
		hosts.started = true
		hosts.events <- container.ContainerEvent{Name: "start", Host: "prod-host", ActorID: "new789"}
		assert.Contains(t, read(), "prod-box")

		hosts.down = "prod-host"
		assert.Equal(t, []string{"dev-box", "prod-box"}, pageHosts(t, h, devUser))
		assert.Contains(t, openStream(t, h, devUser)(), `"name":"prod-box"`)
	})
}

func Test_getSetup_lists_only_agents_a_filtered_user_can_see(t *testing.T) {
	setupTestEnv(t, true)
	h := twoHostsHandler(&twoHosts{}, Config{Setup: SetupConfig{EnvAgents: []string{"10.0.0.1:7007", "10.0.0.2:7007", "10.0.0.3:7007"}}})
	h.hostService = &twoHosts{}
	addresses := func(user auth.User) []string {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/setup", nil)
		h.getSetup(rr, req.WithContext(auth.WithUser(req.Context(), user)))
		require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
		var state setupState
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &state))
		var addresses []string
		for _, a := range state.Agents {
			addresses = append(addresses, a.Address)
		}
		return addresses
	}
	assert.Equal(t, []string{"10.0.0.1:7007"}, addresses(devUser))
	assert.Equal(t, []string{"10.0.0.1:7007", "10.0.0.2:7007", "10.0.0.3:7007"}, addresses(admin))
}

func Test_hostsWithContainers_caps_the_filters_it_remembers(t *testing.T) {
	h := &handler{}
	for i := range maxFilterHosts + 1 {
		h.hostsWithContainers(container.ContainerLabels{"name": {strconv.Itoa(i)}}, []container.Container{{Host: "a"}}, nil)
	}
	assert.Len(t, h.filterHosts, 1, "a new filter past the cap starts over")
}
