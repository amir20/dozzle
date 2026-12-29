package docker

import (
	"context"
	"errors"
	"testing"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/container/docker/swap"
	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/api/types/system"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func (m *mockedProxy) ServiceInspect(_ context.Context, serviceID string, _ client.ServiceInspectOptions) (client.ServiceInspectResult, error) {
	args := m.Called(serviceID)
	return client.ServiceInspectResult{Service: args.Get(0).(swarm.Service)}, args.Error(1)
}

func (m *mockedProxy) ServiceUpdate(_ context.Context, serviceID string, options client.ServiceUpdateOptions) (client.ServiceUpdateResult, error) {
	args := m.Called(serviceID, options)
	return client.ServiceUpdateResult{}, args.Error(0)
}

func replicatedService(replicas uint64) swarm.Service {
	return swarm.Service{
		ID:      "svc1",
		Version: swarm.Version{Index: 42},
		Spec: swarm.ServiceSpec{
			Annotations:  swarm.Annotations{Name: "shop_web", Labels: map[string]string{"keep": "me"}},
			Mode:         swarm.ServiceMode{Replicated: &swarm.ReplicatedService{Replicas: &replicas}},
			TaskTemplate: swarm.TaskSpec{ContainerSpec: &swarm.ContainerSpec{Image: "nginx:1"}},
		},
	}
}

// Only the replica count changes, and the inspected version goes back so a
// concurrent update makes this one fail instead of being undone by it.
func TestScaleService_changesOnlyReplicas(t *testing.T) {
	proxy := &mockedProxy{}
	proxy.On("ServiceInspect", "svc1").Return(replicatedService(2), nil)
	proxy.On("ServiceUpdate", "svc1", mock.Anything).Return(nil)

	require.NoError(t, managerClient(proxy).ScaleService(context.Background(), "svc1", 5))

	options := proxy.Calls[1].Arguments.Get(1).(client.ServiceUpdateOptions)
	assert.Equal(t, uint64(42), options.Version.Index)
	assert.Equal(t, uint64(5), *options.Spec.Mode.Replicated.Replicas)
	assert.Equal(t, "nginx:1", options.Spec.TaskTemplate.ContainerSpec.Image)
	assert.Equal(t, map[string]string{"keep": "me"}, options.Spec.Labels)
}

func TestScaleService_refusesGlobalService(t *testing.T) {
	proxy := &mockedProxy{}
	global := replicatedService(0)
	global.Spec.Mode = swarm.ServiceMode{Global: &swarm.GlobalService{}}
	proxy.On("ServiceInspect", "svc2").Return(global, nil)

	err := managerClient(proxy).ScaleService(context.Background(), "svc2", 3)
	assert.ErrorIs(t, err, container.ErrServiceNotReplicated)
	proxy.AssertNotCalled(t, "ServiceUpdate", mock.Anything, mock.Anything)
}

// A worker, a node outside the swarm (503) and another swarm's manager (404)
// all mean "ask the next host". The engine says so, not the Info read at
// startup, which a promotion or demotion since then would make wrong.
func TestScaleService_refusalsMeanTryTheNextHost(t *testing.T) {
	for name, err := range map[string]error{
		"worker":                  cerrdefs.ErrUnavailable,
		"another swarm's manager": cerrdefs.ErrNotFound,
	} {
		t.Run(name, func(t *testing.T) {
			proxy := &mockedProxy{}
			proxy.On("ServiceInspect", "svc1").Return(swarm.Service{}, err)
			// A worker's Info, as read at startup, must not decide this.
			c := &Client{cli: proxy, host: container.Host{ID: "n"}, info: system.Info{}}

			assert.ErrorIs(t, c.ScaleService(context.Background(), "svc1", 3), container.ErrNotSwarmManager)
			proxy.AssertNotCalled(t, "ServiceUpdate", mock.Anything, mock.Anything)
		})
	}
}

// Any other failure is the answer, and the caller stops asking.
func TestScaleService_otherInspectErrorIsReturned(t *testing.T) {
	proxy := &mockedProxy{}
	proxy.On("ServiceInspect", "svc1").Return(swarm.Service{}, errors.New("boom"))

	err := managerClient(proxy).ScaleService(context.Background(), "svc1", 3)
	assert.ErrorContains(t, err, "boom")
	assert.NotErrorIs(t, err, container.ErrNotSwarmManager)
}

func (m *mockedProxy) DistributionInspect(_ context.Context, image string, _ client.DistributionInspectOptions) (client.DistributionInspectResult, error) {
	args := m.Called(image)
	result := client.DistributionInspectResult{}
	result.Descriptor.Digest = "sha256:new"
	return result, args.Error(0)
}

func TestUpdateService(t *testing.T) {
	inspected := func(image string, resolved error) *mockedProxy {
		svc := replicatedService(2)
		svc.Spec.TaskTemplate.ContainerSpec.Image = image
		proxy := &mockedProxy{}
		proxy.On("ServiceInspect", "svc1").Return(svc, nil)
		proxy.On("DistributionInspect", mock.Anything).Return(resolved)
		return proxy
	}
	for name, test := range map[string]struct {
		image    string
		tag      string
		resolved error
		want     string
	}{
		"deployed with a tag":            {"nginx:1", "", nil, "nginx:1@sha256:new"},
		"resolved by swarm":              {"nginx:1@sha256:old", "", nil, "nginx:1@sha256:new"},
		"no tag":                         {"nginx", "", nil, "nginx:latest@sha256:new"},
		"registry unknown to the engine": {"nginx:1@sha256:old", "", errors.New("boom"), "nginx:1"},
		"another tag":                    {"nginx:1@sha256:old", "2", nil, "nginx:2@sha256:new"},
		"another tag on the same image":  {"nginx:1@sha256:new", "2", nil, "nginx:2@sha256:new"},
		"a tag instead of a digest":      {"nginx@sha256:old", "2", nil, "nginx:2@sha256:new"},
	} {
		t.Run(name, func(t *testing.T) {
			proxy := inspected(test.image, test.resolved)
			proxy.On("ServiceUpdate", "svc1", mock.Anything).Return(nil)
			require.NoError(t, managerClient(proxy).UpdateService(t.Context(), "svc1", test.tag, false))
			options := proxy.Calls[2].Arguments.Get(1).(client.ServiceUpdateOptions)
			assert.Equal(t, uint64(42), options.Version.Index)
			assert.Equal(t, uint64(1), options.Spec.TaskTemplate.ForceUpdate)
			assert.Equal(t, test.want, options.Spec.TaskTemplate.ContainerSpec.Image)
		})
	}

	t.Run("asked twice", func(t *testing.T) {
		proxy := inspected("nginx:1@sha256:new", nil)
		require.NoError(t, managerClient(proxy).UpdateService(t.Context(), "svc1", "", false))
		proxy.AssertNotCalled(t, "ServiceUpdate", mock.Anything, mock.Anything)
	})

	t.Run("two nodes at once", func(t *testing.T) {
		proxy := &mockedProxy{}
		before, after := replicatedService(2), replicatedService(2)
		after.Spec.TaskTemplate.ContainerSpec.Image = "nginx:1@sha256:new"
		proxy.On("ServiceInspect", "svc1").Return(before, nil).Once()
		proxy.On("ServiceInspect", "svc1").Return(after, nil).Once()
		proxy.On("DistributionInspect", "nginx:1").Return(nil)
		proxy.On("ServiceUpdate", "svc1", mock.Anything).Return(errors.New("rpc error: code = Unknown desc = update out of sequence")).Once()
		require.NoError(t, managerClient(proxy).UpdateService(t.Context(), "svc1", "", false))
		proxy.AssertExpectations(t)
	})

	t.Run("pinned in the stack file", func(t *testing.T) {
		svc := replicatedService(2)
		svc.Spec.Labels[swap.StackImageLabel] = "nginx:1@sha256:old"
		proxy := &mockedProxy{}
		proxy.On("ServiceInspect", "svc1").Return(svc, nil)
		assert.ErrorIs(t, managerClient(proxy).UpdateService(t.Context(), "svc1", "", true), container.ErrServicePinned)
		assert.ErrorIs(t, managerClient(proxy).UpdateService(t.Context(), "svc1", "", false), container.ErrServicePinned)
	})

	t.Run("paused rollout", func(t *testing.T) {
		svc := replicatedService(2)
		svc.Spec.TaskTemplate.ContainerSpec.Image = "nginx:1@sha256:new"
		svc.UpdateStatus = &swarm.UpdateStatus{State: swarm.UpdateStatePaused}
		proxy := &mockedProxy{}
		proxy.On("ServiceInspect", "svc1").Return(svc, nil)
		proxy.On("DistributionInspect", "nginx:1").Return(nil)
		proxy.On("ServiceUpdate", "svc1", mock.Anything).Return(nil)
		require.NoError(t, managerClient(proxy).UpdateService(t.Context(), "svc1", "", true))
		proxy.AssertNotCalled(t, "ServiceUpdate", mock.Anything, mock.Anything)
		require.NoError(t, managerClient(proxy).UpdateService(t.Context(), "svc1", "", false))
		proxy.AssertNumberOfCalls(t, "ServiceUpdate", 1)
	})

	worker := &mockedProxy{}
	worker.On("ServiceInspect", "svc1").Return(swarm.Service{}, cerrdefs.ErrUnavailable)
	assert.ErrorIs(t, managerClient(worker).UpdateService(t.Context(), "svc1", "", false), container.ErrNotSwarmManager)
}
