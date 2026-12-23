package container

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

// workerClient is a swarm worker: it pulls, then has no say over the service.
type workerClient struct{ ClientService }

func (workerClient) UpdateContainer(_ context.Context, _ Container, ch chan<- UpdateProgress) (bool, error) {
	defer close(ch)
	ch <- UpdateProgress{Status: UpdatePulling}
	ch <- UpdateProgress{Status: UpdateRecreating}
	return false, ErrNotSwarmManager
}

type managers struct {
	err     error
	updated []string
}

func (m *managers) UpdateService(_ context.Context, id string) error {
	m.updated = append(m.updated, id)
	return m.err
}

func TestContainerServiceUpdatesAWorkersTaskOnAManager(t *testing.T) {
	update := func(services ServiceUpdater) (statuses []string, updated bool, err error) {
		cs := NewContainerService(workerClient{}, Container{Labels: map[string]string{SwarmServiceIDLabel: "svc1"}})
		cs.Services = services
		ch := make(chan UpdateProgress, 10)
		updated, err = cs.Update(t.Context(), UpdateSourceDozzle, ch)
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

	for _, services := range []ServiceUpdater{nil, &managers{err: ErrNotSwarmManager}} {
		statuses, updated, err = update(services)
		assert.ErrorIs(t, err, ErrNotSwarmManager)
		assert.False(t, updated)
		assert.Equal(t, UpdateError, statuses[len(statuses)-1], "whoever watches is told")
	}
}
