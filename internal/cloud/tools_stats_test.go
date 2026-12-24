package cloud

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// coldHost fills its container's history only once somebody subscribes to stats.
type coldHost struct {
	container.ClientService
	c          container.Container
	subscribed atomic.Int32
	silent     bool
	// onSubscribe runs instead of filling the history in place
	onSubscribe func()
}

func (h *coldHost) SubscribeStats(_ context.Context, _ chan<- container.ContainerStat) {
	if h.onSubscribe != nil {
		h.onSubscribe()
	}
	if h.subscribed.Add(1) > 1 || h.silent {
		return
	}
	h.c.Stats.Push(container.ContainerStat{CPUPercent: 10, NetworkRxTotal: 100})
	h.c.Stats.Push(container.ContainerStat{CPUPercent: 20, NetworkRxTotal: 150})
}

type coldHosts []*coldHost

func (hs coldHosts) ListAllContainers(container.ContainerLabels) ([]container.Container, []error) {
	var all []container.Container
	for _, h := range hs {
		all = append(all, h.c)
	}
	return all, nil
}

func (hs coldHosts) FindContainer(host, _ string, _ container.ContainerLabels) (*container.ContainerService, error) {
	for _, h := range hs {
		if h.c.Host == host {
			return container.NewContainerService(h, h.c), nil
		}
	}
	return nil, container.ErrContainerNotFound
}

func (hs coldHosts) Hosts() []container.Host { return nil }

func newColdHost(host, state string) *coldHost {
	return &coldHost{c: container.Container{ID: host + "-c", Name: host + "-c", Host: host, State: state, Stats: utils.NewRingBuffer[container.ContainerStat](300)}}
}

func TestGetRunningContainerStatsStartsStats(t *testing.T) {
	a, b, stopped := newColdHost("a", "running"), newColdHost("b", "running"), newColdHost("s", "exited")
	deps := ToolDeps{HostService: coldHosts{a, b, stopped}}

	for call := int32(1); call <= 2; call++ {
		resp := ExecuteTool(t.Context(), toolGetRunningContainerStats, "{}", deps)
		require.True(t, resp.Success, resp.Error)
		stats := resp.GetContainerStats().Stats
		require.Len(t, stats, 2, "one per running container, on every host")
		for _, s := range stats {
			assert.EqualValues(t, 20, s.CpuPercent)
			assert.EqualValues(t, 50, s.NetworkRx_5Min)
		}
		assert.Equal(t, call, a.subscribed.Load(), "a call with history still renews the idle timer")
		assert.Equal(t, call, b.subscribed.Load())
	}
	assert.Zero(t, stopped.subscribed.Load())
}

func TestGetRunningContainerStatsStopsWaitingWithTheCall(t *testing.T) {
	silent := newColdHost("a", "running")
	silent.silent = true
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(20*time.Millisecond, cancel)

	start := time.Now()
	resp, err := executeGetRunningContainerStats(ctx, ToolDeps{HostService: coldHosts{silent}})
	require.NoError(t, err)
	assert.Empty(t, resp.GetContainerStats().Stats)
	assert.Less(t, time.Since(start), container.FirstStatWait)
}

// A host that never sends a sample, like Kubernetes without metrics-server, costs
// FirstStatWait and not the whole StatsHold. One that did send some is waited for.
func TestGetRunningContainerStatsGivesUpOnASilentHost(t *testing.T) {
	for _, tt := range []struct {
		name    string
		samples []container.ContainerStat
		want    time.Duration
	}{
		{"silent", nil, container.FirstStatWait},
		{"slow", []container.ContainerStat{{CPUPercent: 1}}, container.StatsHold},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				host := newColdHost("a", "running")
				host.silent = true
				host.c.Stats = utils.RingBufferFrom(300, tt.samples)

				start := time.Now()
				_, err := executeGetRunningContainerStats(t.Context(), ToolDeps{HostService: coldHosts{host}})
				require.NoError(t, err)
				assert.Equal(t, tt.want, time.Since(start))
				time.Sleep(container.StatsHold) // HoldStats outlives the call
			})
		})
	}
}

// staleHosts answers late, with what it saw when it was asked, as a list does while
// another host is unreachable.
type staleHosts struct {
	coldHosts
	lists int
}

func (s *staleHosts) ListAllContainers(labels container.ContainerLabels) ([]container.Container, []error) {
	s.lists++
	var all []container.Container
	for _, h := range s.coldHosts {
		c := h.c
		c.Stats = utils.RingBufferFrom(300, h.c.Stats.Data())
		all = append(all, c)
	}
	if s.lists > 1 {
		time.Sleep(6 * time.Second)
	}
	return all, nil
}

func TestGetRunningContainerStatsDoesNotGiveUpOnAnOldList(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		host := newColdHost("a", "running")
		host.silent = true
		time.AfterFunc(2*time.Second, func() {
			host.c.Stats.Push(container.ContainerStat{CPUPercent: 1})
			host.c.Stats.Push(container.ContainerStat{CPUPercent: 2})
		})

		resp, err := executeGetRunningContainerStats(t.Context(), ToolDeps{HostService: &staleHosts{coldHosts: coldHosts{host}}})
		require.NoError(t, err)
		assert.Len(t, resp.GetContainerStats().Stats, 1)
		time.Sleep(container.StatsHold)
	})
}

// flakyHosts leaves the first host out of every list after the first one.
type flakyHosts struct {
	coldHosts
	lists atomic.Int32
}

func (f *flakyHosts) ListAllContainers(labels container.ContainerLabels) ([]container.Container, []error) {
	if f.lists.Add(1) > 1 {
		all, _ := f.coldHosts[1:].ListAllContainers(labels)
		return all, []error{errors.New("host a timed out")}
	}
	return f.coldHosts.ListAllContainers(labels)
}

func TestGetRunningContainerStatsKeepsAHostThatFailsWhileWaiting(t *testing.T) {
	warm, slow := newColdHost("a", "running"), newColdHost("b", "running")
	warm.SubscribeStats(t.Context(), nil)
	slow.silent = true
	// the history of b shows up only in a later list
	late := utils.RingBufferFrom(300, []container.ContainerStat{{CPUPercent: 1}, {CPUPercent: 2}})
	hosts := &flakyHosts{coldHosts: coldHosts{warm, slow}}
	hosts.coldHosts[1].onSubscribe = func() { slow.c.Stats = late }

	resp := ExecuteTool(t.Context(), toolGetRunningContainerStats, "{}", ToolDeps{HostService: hosts})
	require.True(t, resp.Success, resp.Error)
	assert.Len(t, resp.GetContainerStats().Stats, 2)
	assert.Greater(t, hosts.lists.Load(), int32(1), "it had to wait for b")
}

// removingHosts loses one container after the first list.
type removingHosts struct {
	coldHosts
	gone  container.Container
	lists atomic.Int32
}

func (r *removingHosts) ListAllContainers(labels container.ContainerLabels) ([]container.Container, []error) {
	all, errs := r.coldHosts.ListAllContainers(labels)
	if r.lists.Add(1) == 1 {
		all = append(all, r.gone)
	}
	return all, errs
}

func TestGetRunningContainerStatsDoesNotWaitForARemovedContainer(t *testing.T) {
	hosts := &removingHosts{coldHosts: coldHosts{newColdHost("a", "running")}, gone: newColdHost("a", "running").c}
	hosts.gone.ID = "gone"

	start := time.Now()
	resp := ExecuteTool(t.Context(), toolGetRunningContainerStats, "{}", ToolDeps{HostService: hosts})
	require.True(t, resp.Success, resp.Error)
	stats := resp.GetContainerStats().Stats
	require.Len(t, stats, 1)
	assert.Equal(t, "a-c", stats[0].Id)
	assert.Less(t, time.Since(start), container.FirstStatWait)
}
