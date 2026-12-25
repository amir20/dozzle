package notification

import (
	"context"
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalizeEvent(t *testing.T) {
	tests := []struct {
		name           string
		event          container.ContainerEvent
		wantName       string
		wantAttributes map[string]string
	}{
		{
			name:           "unhealthy health event is normalized",
			event:          container.ContainerEvent{Name: "health_status: unhealthy"},
			wantName:       "health_status",
			wantAttributes: map[string]string{"healthStatus": "unhealthy"},
		},
		{
			name:           "healthy health event is normalized",
			event:          container.ContainerEvent{Name: "health_status: healthy"},
			wantName:       "health_status",
			wantAttributes: map[string]string{"healthStatus": "healthy"},
		},
		{
			name: "existing attributes are preserved",
			event: container.ContainerEvent{
				Name:            "health_status: unhealthy",
				ActorAttributes: map[string]string{"name": "postgres"},
			},
			wantName:       "health_status",
			wantAttributes: map[string]string{"name": "postgres", "healthStatus": "unhealthy"},
		},
		{
			name:           "non-health events are left untouched",
			event:          container.ContainerEvent{Name: "die", ActorAttributes: map[string]string{"exitCode": "1"}},
			wantName:       "die",
			wantAttributes: map[string]string{"exitCode": "1"},
		},
		{
			name:           "bare health_status name is left untouched",
			event:          container.ContainerEvent{Name: "health_status"},
			wantName:       "health_status",
			wantAttributes: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			event := tt.event
			normalizeEvent(&event)
			assert.Equal(t, tt.wantName, event.Name)
			assert.Equal(t, tt.wantAttributes, event.ActorAttributes)
		})
	}
}

// The store hands every subscriber the same ActorAttributes map, and the agent
// stream marshals it while this listener runs, so normalizing must not write to it.
func TestNormalizeEventLeavesSharedAttributesAlone(t *testing.T) {
	shared := map[string]string{"name": "postgres"}
	event := container.ContainerEvent{Name: "health_status: unhealthy", ActorAttributes: shared}

	normalizeEvent(&event)

	assert.Equal(t, map[string]string{"name": "postgres"}, shared)
	assert.Equal(t, map[string]string{"name": "postgres", "healthStatus": "unhealthy"}, event.ActorAttributes)
}

func TestNormalizeEventWhileAnotherSubscriberReads(t *testing.T) {
	shared := map[string]string{"name": "postgres", "image": "postgres:17"}

	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 1000 {
			for k, v := range shared {
				_, _ = k, v
			}
		}
	}()

	for range 1000 {
		event := container.ContainerEvent{Name: "health_status: healthy", ActorAttributes: shared}
		normalizeEvent(&event)
	}
	<-done
}

// Ensures the documented health alert expression actually matches a normalized event.
func TestNormalizedHealthEventMatchesSubscription(t *testing.T) {
	event := container.ContainerEvent{Name: "health_status: unhealthy"}
	normalizeEvent(&event)

	require.True(t, allowedEventNames[event.Name], "normalized event must pass the allowlist")

	sub := &Subscription{
		EventExpression: `name == "health_status" && attributes["healthStatus"] == "unhealthy"`,
	}
	program, err := CompileEventExpression(sub.EventExpression)
	require.NoError(t, err)
	sub.EventProgram = program

	notificationEvent := types.NotificationEvent{
		Name:       event.Name,
		Attributes: event.ActorAttributes,
	}
	assert.True(t, sub.MatchesEvent(notificationEvent))

	healthy := container.ContainerEvent{Name: "health_status: healthy"}
	normalizeEvent(&healthy)
	assert.False(t, sub.MatchesEvent(types.NotificationEvent{
		Name:       healthy.Name,
		Attributes: healthy.ActorAttributes,
	}))
}

// updateHostClient is a host an update ran on, possibly an agent the
// listener's own clients do not include.
type updateHostClient struct {
	container.ClientService
	host string
	c    container.Container
}

func (u *updateHostClient) Host(context.Context) (container.Host, error) {
	return container.Host{ID: u.host}, nil
}

func (u *updateHostClient) FindContainer(_ context.Context, id string, _ container.ContainerLabels) (container.Container, error) {
	if id != u.c.ID {
		return container.Container{}, container.ErrContainerNotFound
	}
	return u.c, nil
}

// removedContainerClient has already dropped the container its event is about.
type removedContainerClient struct {
	updateHostClient
	event container.ContainerEvent
}

func (r *removedContainerClient) SubscribeEvents(_ context.Context, events chan<- container.ContainerEvent) {
	events <- r.event
}

func TestDestroyEventIsRaisedForARemovedContainer(t *testing.T) {
	web := &container.Container{ID: "aaaaaaaaaaaa", Name: "web", Host: "local"}
	other := &removedContainerClient{updateHostClient: updateHostClient{host: "other"}, event: container.ContainerEvent{Name: "create"}}
	local := &removedContainerClient{
		updateHostClient: updateHostClient{host: "local"},
		event:            container.ContainerEvent{Name: "destroy", ActorID: web.ID, Host: "local", Container: web},
	}

	l := NewContainerEventListener(t.Context(), []container.ClientService{other, local})
	l.Start()
	defer l.Stop()

	select {
	case entry := <-l.Channel():
		assert.Equal(t, "destroy", entry.Event.Name)
		assert.Equal(t, "web", entry.Container.Name)
		assert.Equal(t, "local", entry.Host.ID)
	case <-time.After(time.Second):
		t.Fatal("no destroy event")
	}
}

// A destroy without its container is one the store never had, or a second one for a
// removal that was announced already. The cache can still know it from its die.
func TestDestroyEventWithoutItsContainerIsDropped(t *testing.T) {
	client := &removedContainerClient{
		updateHostClient: updateHostClient{host: "local"},
		event:            container.ContainerEvent{Name: "destroy", ActorID: "aaaaaaaaaaaa", Host: "local"},
	}

	l := NewContainerEventListener(t.Context(), []container.ClientService{client})
	l.cache.Store("aaaaaaaaaaaa", containerInfo{container: container.Container{ID: "aaaaaaaaaaaa"}, host: container.Host{ID: "local"}})
	l.Start()
	defer l.Stop()

	select {
	case entry := <-l.Channel():
		t.Fatalf("unexpected event %+v", entry.Event)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestUpdateRecordRaisesUpdateEvent(t *testing.T) {
	records := container.NewUpdateRecords()
	other := &updateHostClient{host: "local", c: container.Container{ID: "aaaaaaaaaaaa"}}
	agent := &updateHostClient{host: "agent-1", c: container.Container{ID: "bbbbbbbbbbbb", Name: "web"}}

	l := NewContainerEventListener(t.Context(), nil)
	l.ListenToUpdates(records, func() []container.ClientService { return []container.ClientService{other, agent} })
	l.Start()
	defer l.Stop()

	records.Add(container.UpdateRecord{
		Host:       "agent-1",
		Name:       "web",
		OldID:      "cccccccccccc",
		NewID:      "bbbbbbbbbbbb",
		ImageRef:   "nginx:latest",
		FromDigest: "nginx@sha256:1111111111111111",
		ToDigest:   "nginx@sha256:2222222222222222",
		Source:     container.UpdateSourceSchedule,
		At:         time.Now(),
	})

	select {
	case entry := <-l.Channel():
		assert.Equal(t, UpdateEventName, entry.Event.Name)
		assert.Equal(t, "bbbbbbbbbbbb", entry.Event.ActorID)
		assert.Equal(t, "web", entry.Container.Name)
		assert.Equal(t, "agent-1", entry.Host.ID)
		assert.Equal(t, map[string]string{
			"source":     "schedule",
			"rolledBack": "false",
			"image":      "nginx:latest",
			"fromDigest": "nginx@sha256:1111111111111111",
			"toDigest":   "nginx@sha256:2222222222222222",
		}, entry.Event.ActorAttributes)
	case <-time.After(time.Second):
		t.Fatal("no update event")
	}
}

func TestUpdateRecordOnUnknownHostIsDropped(t *testing.T) {
	records := container.NewUpdateRecords()
	local := &updateHostClient{host: "local", c: container.Container{ID: "bbbbbbbbbbbb"}}

	l := NewContainerEventListener(t.Context(), nil)
	l.ListenToUpdates(records, func() []container.ClientService { return []container.ClientService{local} })
	l.Start()
	defer l.Stop()

	records.Add(container.UpdateRecord{Host: "gone", NewID: "bbbbbbbbbbbb", At: time.Now()})

	select {
	case entry := <-l.Channel():
		t.Fatalf("unexpected event %+v", entry.Event)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestDescribeUpdate(t *testing.T) {
	assert.Equal(t, "Container updated: nginx:latest (111111111111 → 222222222222)", describeUpdate(map[string]string{
		"image":      "nginx:latest",
		"fromDigest": "nginx@sha256:1111111111111111",
		"toDigest":   "sha256:2222222222222222",
		"rolledBack": "false",
	}))
	assert.Equal(t, "Container update rolled back: app:dev", describeUpdate(map[string]string{
		"image":      "app:dev",
		"rolledBack": "true",
	}))
}

// The starter rule the Cloud welcome modal offers matches an update event.
func TestUpdateEventMatchesStarterRule(t *testing.T) {
	program, err := CompileEventExpression(`name == "update"`)
	require.NoError(t, err)
	sub := &Subscription{EventExpression: `name == "update"`, EventProgram: program}

	event := updateEvent(container.UpdateRecord{Source: container.UpdateSourceDozzle})
	assert.True(t, sub.MatchesEvent(types.NotificationEvent{Name: event.Name, Attributes: event.ActorAttributes}))
}

type eventsClient struct {
	container.ClientService
	ctx context.Context
}

func (c *eventsClient) SubscribeEvents(ctx context.Context, _ chan<- container.ContainerEvent) {
	c.ctx = ctx
}

// An enabled event alert must not keep every container's stats streaming.
func TestEventListenerDoesNotStartStats(t *testing.T) {
	client := &eventsClient{}
	l := NewContainerEventListener(t.Context(), []container.ClientService{client})
	l.Start()
	defer l.Stop()

	require.NotNil(t, client.ctx)
	assert.False(t, container.StatsWanted(client.ctx))
}
