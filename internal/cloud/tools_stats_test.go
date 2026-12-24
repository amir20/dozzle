package cloud

import (
	"context"
	"sync/atomic"
	"testing"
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
}

func (h *coldHost) SubscribeStats(_ context.Context, _ chan<- container.ContainerStat) {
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
	assert.Less(t, time.Since(start), statsHold/2)
}
