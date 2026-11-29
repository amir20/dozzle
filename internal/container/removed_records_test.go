package container

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestRemoved(now *time.Time) *RemovedRecords {
	rr := NewRemovedRecords()
	rr.now = func() time.Time { return *now }
	return rr
}

func removed(id, name, host string, at time.Time) RemovedContainer {
	return RemovedContainer{ID: id, Name: name, Host: host, RemovedAt: at}
}

func ids(records []RemovedContainer) []string {
	out := []string{}
	for _, r := range records {
		out = append(out, r.ID)
	}
	return out
}

func TestRemovedRecords_keeps_20_per_host(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	rr := newTestRemoved(&now)
	for i := range 25 {
		rr.Add(removed(fmt.Sprintf("a%02d", i), fmt.Sprintf("app-%d", i), "one", now.Add(time.Duration(i)*time.Second)))
	}
	rr.Add(removed("b", "other", "two", now))

	list := rr.List()
	require.Len(t, list, 21)
	assert.Equal(t, "a24", list[0].ID, "newest first")
	assert.NotContains(t, ids(list), "a04", "the oldest past the cap are dropped")
	assert.Contains(t, ids(list), "a05")
	assert.Contains(t, ids(list), "b", "the cap is per host")
}

func TestRemovedRecords_forgets_after_a_day(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	rr := newTestRemoved(&now)
	rr.Add(removed("old", "old", "one", now.Add(-25*time.Hour)))
	rr.Add(removed("new", "new", "one", now.Add(-time.Hour)))
	assert.Equal(t, []string{"new"}, ids(rr.List()))

	now = now.Add(24 * time.Hour)
	assert.Empty(t, rr.List())
}

func TestRemovedRecords_drops_a_name_running_again(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	rr := newTestRemoved(&now)
	rr.Add(removed("web1", "web", "one", now))
	rr.Add(removed("web2", "0123456789ab_web", "one", now))
	rr.Add(removed("api", "api-dozzle-old-0123456789ab", "one", now))
	rr.Add(removed("web3", "web", "two", now))

	rr.Forget("one", RunningNames([]Container{{Name: "web", State: "running"}, {Name: "api", State: "exited"}}))

	assert.ElementsMatch(t, []string{"api", "web3"}, ids(rr.List()), "only running names on that host count, recreate names included")
}

func TestRemovedRecords_Follow(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	rr := newTestRemoved(&now)
	running := map[string]map[string]bool{"one": {"db": true}}
	runningNames := func(host string) map[string]bool { return running[host] }

	changed := make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	rr.Subscribe(ctx, changed)

	events := make(chan ContainerEvent)
	go rr.Follow(ctx, events, runningNames)

	events <- ContainerEvent{Name: "destroy", Host: "one", ActorID: "web1", Container: &Container{
		ID: "web1", Name: "web", Image: "nginx", State: "exited", ExitCode: 137, OOMKilled: true,
	}}
	<-changed
	list := rr.List()
	require.Len(t, list, 1)
	assert.Equal(t, "one", list[0].Host, "the host comes from the event when the container has none")
	require.NotNil(t, list[0].ExitCode)
	assert.Equal(t, 137, *list[0].ExitCode)
	assert.True(t, list[0].OOMKilled)
	assert.Equal(t, now, list[0].RemovedAt)

	// a recreate that started its successor first leaves no ghost
	events <- ContainerEvent{Name: "destroy", Host: "one", ActorID: "db1", Container: &Container{ID: "db1", Name: "0123456789ab_db"}}
	// a destroy the store never knew carries nothing to remember
	events <- ContainerEvent{Name: "destroy", Host: "one", ActorID: "x"}

	running["one"]["web"] = true
	events <- ContainerEvent{Name: "start", Host: "one", ActorID: "web2"}
	<-changed
	assert.Empty(t, rr.List())
}

func TestRemovedFrom_only_knows_an_exit_code_once_exited(t *testing.T) {
	r := RemovedFrom(Container{ID: "a", State: "running"}, time.Now())
	assert.Nil(t, r.ExitCode)
}
