package container

import (
	"context"
	"fmt"
	"slices"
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

// shown is what the sidebar lists: records no running container replaced.
func shown(records []RemovedContainer) []RemovedContainer {
	return slices.DeleteFunc(records, func(r RemovedContainer) bool { return r.Replaced })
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

	assert.ElementsMatch(t, []string{"api", "web3"}, ids(shown(rr.List())), "only running names on that host count, recreate names included")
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

	// a recreate that started its successor first is replaced from the start
	events <- ContainerEvent{Name: "destroy", Host: "one", ActorID: "db1", Container: &Container{ID: "db1", Name: "0123456789ab_db"}}
	// a destroy the store never knew carries nothing to remember
	events <- ContainerEvent{Name: "destroy", Host: "one", ActorID: "x"}

	running["one"]["web"] = true
	events <- ContainerEvent{Name: "start", Host: "one", ActorID: "web2"}
	require.Eventually(t, func() bool { return len(shown(rr.List())) == 0 }, time.Second, 10*time.Millisecond)
	assert.ElementsMatch(t, []string{"web1", "db1"}, ids(rr.List()), "replaced records stay for the title menu")
}

func TestRemovedRecords_Follow_forgets_a_redeployed_workload(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	rr := newTestRemoved(&now)
	running := map[string]bool{}
	changed := make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	rr.Subscribe(ctx, changed)
	events := make(chan ContainerEvent)
	go rr.Follow(ctx, events, func(string) map[string]bool { return running })

	pod := func(name string, state string) *Container {
		return &Container{ID: "ns:" + name + ":app", Name: name + "/app", State: state, Labels: map[string]string{
			"@k8s.namespace": "ns", "@k8s.workload.kind": "Deployment", "@k8s.workload.name": "web",
		}}
	}
	task := func(id string, state string) *Container {
		return &Container{ID: id, Name: "web.1." + id, State: state, Labels: map[string]string{SwarmServiceNameLabel: "stack_web"}}
	}

	events <- ContainerEvent{Name: "destroy", Host: "one", Container: pod("web-7d9f8b6c4d-x2k4l", "exited")}
	<-changed
	events <- ContainerEvent{Name: "destroy", Host: "one", Container: task("aaaaaaaaaaaaaaaaaaaaaaaaa", "exited")}
	<-changed
	require.Len(t, rr.List(), 2)

	// a pod that is only being created is no successor yet
	events <- ContainerEvent{Name: "create", Host: "one", Container: pod("web-7d9f8b6c4d-q8z2m", "created")}
	running[WorkloadOf(*pod("web-7d9f8b6c4d-q8z2m", "running"))] = true
	// kubernetes sends no start: the successor arrives as an update that runs
	events <- ContainerEvent{Name: "update", Host: "one", Container: pod("web-7d9f8b6c4d-q8z2m", "running")}
	<-changed
	require.Len(t, shown(rr.List()), 1, "the new pod of the Deployment replaces the old one")

	running[WorkloadOf(*task("bbbbbbbbbbbbbbbbbbbbbbbbb", "running"))] = true
	events <- ContainerEvent{Name: "start", Host: "one", ActorID: "bbbbbbbbbbbbbbbbbbbbbbbbb"}
	<-changed
	assert.Empty(t, shown(rr.List()), "the new task of the swarm service replaces the old one")
}

func TestRemovedFrom_only_knows_an_exit_code_once_exited(t *testing.T) {
	r := RemovedFrom(Container{ID: "a", State: "running"}, time.Now())
	assert.Nil(t, r.ExitCode)
}

func TestRemovedRecords_Follow_workload_moved_to_another_node(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	rr := newTestRemoved(&now)
	task := func(id string, state string) *Container {
		return &Container{ID: id, Name: "web.1." + id, State: state, Labels: map[string]string{SwarmServiceNameLabel: "stack_web"}}
	}
	running := map[string]map[string]bool{"one": {}, "two": {}}
	runningNames := func(host string) map[string]bool {
		if host == "" {
			all := map[string]bool{}
			for _, names := range running {
				for n := range names {
					all[n] = true
				}
			}
			return all
		}
		return running[host]
	}
	changed := make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	rr.Subscribe(ctx, changed)
	events := make(chan ContainerEvent)
	go rr.Follow(ctx, events, runningNames)

	events <- ContainerEvent{Name: "destroy", Host: "one", Container: task("aaaaaaaaaaaaaaaaaaaaaaaaa", "exited")}
	<-changed
	require.Len(t, rr.List(), 1)

	running["two"][WorkloadOf(*task("bbbbbbbbbbbbbbbbbbbbbbbbb", "running"))] = true
	events <- ContainerEvent{Name: "start", Host: "two", ActorID: "bbbbbbbbbbbbbbbbbbbbbbbbb"}
	require.Eventually(t, func() bool { return len(shown(rr.List())) == 0 }, time.Second, 10*time.Millisecond,
		"the service now runs on node two, so node one keeps no ghost")

	events <- ContainerEvent{Name: "destroy", Host: "one", Container: task("ccccccccccccccccccccccccc", "exited")}
	events <- ContainerEvent{Name: "destroy", Host: "one", Container: &Container{ID: "plain", Name: "plain", State: "exited"}}
	events <- ContainerEvent{Name: "create", Host: "one"} // a no-op that returns once the destroys are handled
	assert.Equal(t, []string{"plain"}, ids(shown(rr.List())), "an old task is no ghost while its service runs on another node")
}

func TestRemovedRecords_Seed(t *testing.T) {
	now := time.Now()
	rr := newTestRemoved(&now)
	exit := 137
	rr.Add(RemovedContainer{ID: "known", Name: "db", Host: "h1", ExitCode: &exit, RemovedAt: now})

	rr.Seed([]RemovedContainer{
		FromCloud("gone", "worker", "h1", "alpine", "shop", now.Add(-time.Hour), nil, false, time.Time{}, time.Time{}),
		FromCloud("known", "db", "h1", "postgres", "", now.Add(-time.Hour), nil, false, time.Time{}, time.Time{}),                 // held already, with its exit code
		FromCloud("stopped", "cron", "h1", "alpine", "", now.Add(-time.Hour), nil, false, time.Time{}, time.Time{}),               // still here, stopped
		FromCloud("old-web", "web", "h1", "nginx", "", now.Add(-time.Hour), nil, false, time.Time{}, time.Time{}),                 // replaced by a running web
		FromCloud("stale", "batch", "h1", "alpine", "", now.Add(-RemovedKeepFor-time.Hour), nil, false, time.Time{}, time.Time{}), // past the day
	}, []Container{
		{ID: "stopped", Name: "cron", Host: "h1", State: "exited"},
		{ID: "new-web", Name: "web", Host: "h1", State: "running"},
	})

	list := rr.List()
	assert.ElementsMatch(t, []string{"gone", "known"}, ids(shown(slices.Clone(list))))
	assert.Contains(t, ids(list), "old-web", "a replaced one stays for the title menu")
	got := map[string]RemovedContainer{}
	for _, r := range list {
		got[r.ID] = r
	}
	assert.Equal(t, "shop", got["gone"].Group)
	assert.Equal(t, 137, *got["known"].ExitCode, "what Dozzle saw removed keeps its exit code")
}

// Cloud names a swarm task by its slot; a newer task running in that slot replaced it.
func TestRemovedRecords_Seed_swarm_slot_running_again(t *testing.T) {
	now := time.Now()
	rr := newTestRemoved(&now)
	rr.Seed([]RemovedContainer{FromCloud("old-task", "shop_api.1", "h1", "app", "shop", now, nil, false, time.Time{}, time.Time{})}, []Container{
		{ID: "new-task", Name: "shop_api.1.abcdefghijklmnopqrstuvwxy", Host: "h1", State: "running",
			Labels: map[string]string{SwarmServiceNameLabel: "shop_api"}},
	})
	assert.Empty(t, shown(rr.List()))
}

// Redeploys fill their own slots, so the container that was really removed stays.
func TestRemovedRecords_replaced_do_not_evict_removed(t *testing.T) {
	now := time.Now()
	rr := newTestRemoved(&now)
	rr.Add(removed("gone", "worker", "h1", now))
	for i := range removedPerHost + 5 {
		r := removed(fmt.Sprintf("old-%d", i), "web", "h1", now)
		r.Replaced = true
		rr.Add(r)
	}
	list := rr.List()
	assert.Len(t, list, removedPerHost+1)
	assert.Contains(t, ids(list), "gone")
}

// A pod's record names only the pod, which a rollout replaces, so it would stay as a
// ghost beside the Deployment's running pod: k8s records are not seeded.
func TestRemovedRecords_Seed_skips_k8s_pods(t *testing.T) {
	now := time.Now()
	rr := newTestRemoved(&now)
	rr.Seed([]RemovedContainer{FromCloud("old-pod", "api-7d9f8b6c4-x2k1q/api", "h1", "app", "", now, nil, false, time.Time{}, time.Time{})}, nil)
	assert.Empty(t, rr.List())
}

// A removal Cloud was told about comes back with its exit code and removal time; one
// it never heard of says only when its last line was.
func TestFromCloud(t *testing.T) {
	lastLog := time.Date(2026, 11, 29, 13, 0, 0, 0, time.UTC)
	removedAt := lastLog.Add(time.Minute)
	exit := 137

	told := FromCloud("c1", "api", "h", "app", "", lastLog, &exit, true, lastLog, removedAt)
	assert.False(t, told.FromCloud)
	assert.Equal(t, removedAt, told.RemovedAt)
	assert.Equal(t, 137, *told.ExitCode)
	assert.True(t, told.OOMKilled)

	unseen := FromCloud("c2", "job", "h", "app", "", lastLog, nil, false, time.Time{}, time.Time{})
	assert.True(t, unseen.FromCloud)
	assert.Equal(t, lastLog, unseen.RemovedAt)
	assert.Equal(t, lastLog, unseen.FinishedAt)
	assert.Nil(t, unseen.ExitCode)
}

func TestRemovedRecords_Find_does_not_leak_unknown_hosts(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	rr := newTestRemoved(&now)

	for _, host := range []string{"unknown-1", "unknown-2", "unknown-3"} {
		_, found := rr.Find(host, "missing")
		assert.False(t, found)
	}
	assert.Empty(t, rr.byHost)
}

func TestRemovedRecords_evicts_empty_host_keys(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	rr := newTestRemoved(&now)

	// Expired record evicted on Find
	rr.Add(removed("a", "app", "one", now))
	now = now.Add(RemovedKeepFor + time.Minute)
	_, found := rr.Find("one", "a")
	assert.False(t, found)
	assert.NotContains(t, rr.byHost, "one")

	// Expired record evicted on List
	rr.Add(removed("b", "app", "two", now))
	now = now.Add(RemovedKeepFor + time.Minute)
	assert.Empty(t, rr.List())
	assert.NotContains(t, rr.byHost, "two")

	// Adding or seeding already-expired records must not leave empty host keys
	staleAt := now.Add(-RemovedKeepFor - time.Hour)
	rr.Add(removed("stale1", "app", "three", staleAt))
	rr.Seed([]RemovedContainer{
		FromCloud("stale2", "batch", "four", "alpine", "", staleAt, nil, false, time.Time{}, time.Time{}),
	}, nil)
	assert.Empty(t, rr.byHost)
}
