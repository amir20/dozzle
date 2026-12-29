package container

import (
	"context"
	"testing"

	"github.com/amir20/dozzle/internal/imagecheck"
	"github.com/stretchr/testify/assert"
)

// workerClient is a swarm worker: it pulls, then has no say over the service.
type workerClient struct{ ClientService }

func (workerClient) UpdateContainer(_ context.Context, _ Container, _ string, ch chan<- UpdateProgress) (bool, error) {
	defer close(ch)
	ch <- UpdateProgress{Status: UpdatePulling}
	ch <- UpdateProgress{Status: UpdateRecreating}
	return false, ErrNotSwarmManager
}

func (workerClient) CheckImageUpdate(context.Context, Container, bool) (imagecheck.Result, error) {
	return imagecheck.Result{Status: imagecheck.StatusUpdateAvailable}, nil
}

type managers struct {
	err     error
	updated []string
}

func (m *managers) UpdateService(_ context.Context, id, tag string, _ bool) error {
	m.updated = append(m.updated, id+tag)
	return m.err
}

func TestContainerServiceUpdatesAWorkersTaskOnAManager(t *testing.T) {
	update := func(services ServiceUpdater) (statuses []string, updated bool, err error) {
		cs := NewContainerService(workerClient{}, Container{Labels: map[string]string{SwarmServiceIDLabel: "svc1"}})
		cs.Services = services
		ch := make(chan UpdateProgress, 10)
		updated, err = cs.Update(t.Context(), UpdateSourceDozzle, "", ch)
		for p := range ch {
			statuses = append(statuses, p.Status)
		}
		return statuses, updated, err
	}

	reachable := &managers{}
	statuses, updated, err := update(reachable)
	assert.NoError(t, err)
	assert.True(t, updated)
	assert.Equal(t, []string{UpdatePulling, UpdateRecreating, UpdateDone}, statuses)
	assert.Equal(t, []string{"svc1"}, reachable.updated)

	cs := NewContainerService(workerClient{}, Container{Image: "nginx:1.27", Labels: map[string]string{SwarmServiceIDLabel: "svc1"}})
	cs.Services = &managers{}
	_, err = cs.Update(t.Context(), UpdateSourceDozzle, ":1.28", make(chan UpdateProgress, 10))
	assert.Error(t, err, "not a tag")
	_, err = cs.Update(t.Context(), UpdateSourceDozzle, "1.28", make(chan UpdateProgress, 10))
	assert.NoError(t, err)
	assert.Equal(t, []string{"svc11.28"}, cs.Services.(*managers).updated, "the manager is told the tag")

	for _, services := range []ServiceUpdater{nil, &managers{err: ErrNotSwarmManager}} {
		statuses, updated, err = update(services)
		assert.ErrorIs(t, err, ErrNotSwarmManager)
		assert.False(t, updated)
		assert.Equal(t, UpdateError, statuses[len(statuses)-1], "whoever watches is told")
	}
}

func TestContainerServiceAsksAManagerIfATaskIsPinned(t *testing.T) {
	for want, err := range map[imagecheck.Status]error{
		imagecheck.StatusPinned:          ErrServicePinned,
		imagecheck.StatusUpdateAvailable: ErrNotSwarmManager,
	} {
		cs := NewContainerService(workerClient{}, Container{Labels: map[string]string{SwarmServiceIDLabel: "svc1"}})
		cs.Services = &managers{err: err}
		result, checkErr := cs.CheckImageUpdate(t.Context(), false)
		assert.NoError(t, checkErr)
		assert.Equal(t, want, result.Status)
	}
}
