package hostservice

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/puzpuzpuz/xsync/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

// A workload is matched on namespace, kind and name together, so a same-named
// Deployment in another namespace never counts as visible.
func TestWorkloadVisible(t *testing.T) {
	containers := []container.Container{{Labels: map[string]string{
		"@k8s.namespace":     "default",
		"@k8s.owner.count":   "2",
		"@k8s.owner.0.kind":  "ReplicaSet",
		"@k8s.owner.0.name":  "api-6f88b977f4",
		"@k8s.owner.1.kind":  "Deployment",
		"@k8s.owner.1.name":  "api",
		"@k8s.workload.kind": "Deployment",
		"@k8s.workload.name": "api",
	}}}

	assert.True(t, workloadVisible(containers, "default", "Deployment", "api"))
	assert.False(t, workloadVisible(containers, "prod", "Deployment", "api"))
	assert.False(t, workloadVisible(containers, "default", "StatefulSet", "api"))
	assert.False(t, workloadVisible(containers, "default", "Deployment", "web"))
	assert.False(t, workloadVisible(nil, "default", "Deployment", "api"))
}

// An operator's custom resource sits above the StatefulSet, so the StatefulSet
// is not the top of the chain but is still what gets rolled out.
func TestWorkloadVisibleBelowCustomResource(t *testing.T) {
	containers := []container.Container{{Labels: map[string]string{
		"@k8s.namespace":     "monitoring",
		"@k8s.owner.count":   "2",
		"@k8s.owner.0.kind":  "StatefulSet",
		"@k8s.owner.0.name":  "prometheus-main",
		"@k8s.owner.1.kind":  "Prometheus",
		"@k8s.owner.1.name":  "main",
		"@k8s.workload.kind": "Prometheus",
		"@k8s.workload.name": "main",
	}}}

	assert.True(t, workloadVisible(containers, "monitoring", "StatefulSet", "prometheus-main"))
}

func TestNodeToHostReadsReadyCondition(t *testing.T) {
	node := &corev1.Node{
		Name: "worker-2",
		Status: corev1.NodeStatus{
			Capacity: corev1.ResourceList{
				corev1.ResourceCPU:    resource.MustParse("4"),
				corev1.ResourceMemory: resource.MustParse("8Gi"),
			},
			Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionFalse}},
		},
	}

	host := nodeToHost(node)
	assert.Equal(t, "worker-2", host.ID)
	assert.Equal(t, 4, host.NCPU)
	assert.False(t, host.Available)

	node.Status.Conditions[0].Status = corev1.ConditionTrue
	assert.True(t, nodeToHost(node).Available)
}

func TestSetHostPublishesOnlyChanges(t *testing.T) {
	m := &K8sClientManager{
		hosts:           xsync.NewMap[string, container.Host](),
		hostSubscribers: xsync.NewMap[*hostSubscriber, struct{}](),
	}
	updates := make(chan container.Host, 10)
	m.Subscribe(t.Context(), updates)

	added := container.Host{ID: "worker-2", Name: "worker-2", Type: "k8s", Available: true}
	m.setHost(added)
	m.setHost(added) // a status heartbeat with nothing new
	gone := added
	gone.Available = false
	m.setHost(gone)

	assert.Equal(t, added, <-updates)
	assert.Equal(t, gone, <-updates)
	assert.Empty(t, updates)
	assert.Equal(t, []container.Host{gone}, m.Hosts(t.Context()))
}

// RolloutRestart looks for the workload with workloadVisible among the pods
// withinActionLabels keeps, so a workload whose pods are all outside a user's
// action_filters is never found. This pins the two helpers together.
func TestWithinActionLabels(t *testing.T) {
	pod := func(app string) container.Container {
		return container.Container{Labels: map[string]string{
			"app":                app,
			"@k8s.namespace":     "default",
			"@k8s.owner.count":   "1",
			"@k8s.owner.0.kind":  "Deployment",
			"@k8s.owner.0.name":  app,
			"@k8s.workload.kind": "Deployment",
			"@k8s.workload.name": app,
		}}
	}
	pods := []container.Container{pod("api"), pod("worker")}
	onlyAPI := container.ContainerLabels{"label": {"app=api"}}

	assert.True(t, workloadVisible(withinActionLabels(pods, onlyAPI), "default", "Deployment", "api"))
	assert.False(t, workloadVisible(withinActionLabels(pods, onlyAPI), "default", "Deployment", "worker"))
	assert.True(t, workloadVisible(withinActionLabels(pods, nil), "default", "Deployment", "worker"))
	assert.Len(t, pods, 2, "the caller's list is left alone")
}

// clusterManager stands in for K8sClientManager: one client answers for every node.
type clusterManager struct{ listManager }

func (m *clusterManager) Find(string) (container.ClientService, bool) { return m.clients[0], true }
func (m *clusterManager) RetryAndList() ([]container.ClientService, []error) {
	return m.clients, nil
}
func (m *clusterManager) servesManyHosts() {}

type restartService struct {
	containersService
	restarted string
}

func (s *restartService) RolloutRestart(_ context.Context, namespace, kind, name string) error {
	s.restarted = namespace + "/" + kind + "/" + name
	return nil
}

// The cluster client lists every node's pods, so a per-node listing is narrowed
// to that node. A manager with a client per host is left alone: an agent that
// came back under a new id still lists its containers before it is re-keyed.
func TestListContainersForHostNarrowsOnlyClusterManagers(t *testing.T) {
	pods := []container.Container{{ID: "a", Host: "node-1"}, {ID: "b", Host: "node-2"}}
	cluster := &clusterManager{listManager{clients: []container.ClientService{&containersService{containers: pods}}}}

	list, err := NewMultiHostService(cluster, time.Second).ListContainersForHost("node-2", nil)
	require.NoError(t, err)
	assert.Equal(t, []container.Container{{ID: "b", Host: "node-2"}}, list)

	perHost := managerWith(map[string]container.ClientService{"old-id": &containersService{containers: pods}})
	list, err = NewMultiHostService(perHost, time.Second).ListContainersForHost("old-id", nil)
	require.NoError(t, err)
	assert.Len(t, list, 2)
}

func TestRolloutRestartFindsOnlyVisibleWorkloads(t *testing.T) {
	pod := container.Container{Labels: map[string]string{
		"@k8s.namespace":    "default",
		"@k8s.owner.count":  "1",
		"@k8s.owner.0.kind": "Deployment",
		"@k8s.owner.0.name": "api",
	}}
	svc := &restartService{containers: []container.Container{pod}}
	m := NewMultiHostService(&clusterManager{listManager{clients: []container.ClientService{svc}}}, time.Second)

	require.NoError(t, m.RolloutRestart(t.Context(), "default", "Deployment", "api", nil, nil))
	assert.Equal(t, "default/Deployment/api", svc.restarted)

	assert.ErrorIs(t, m.RolloutRestart(t.Context(), "default", "Deployment", "web", nil, nil), ErrWorkloadNotFound)
}

// deadlineService records whether the ctx it was called with has a deadline.
type deadlineService struct {
	containersService
	hadDeadline bool
}

func (s *deadlineService) ListContainers(ctx context.Context, _ container.ContainerLabels) ([]container.Container, error) {
	_, s.hadDeadline = ctx.Deadline()
	return nil, nil
}

// k8s waits on the whole cluster's list, so a per-node listing is not cut
// short by the timeout; per-host managers keep it.
func TestListContainersForHostTimeoutOnlyPerHost(t *testing.T) {
	svc := &deadlineService{}
	_, err := NewMultiHostService(&clusterManager{listManager{clients: []container.ClientService{svc}}}, time.Second).ListContainersForHost("node-1", nil)
	require.NoError(t, err)
	assert.False(t, svc.hadDeadline)

	svc = &deadlineService{}
	_, err = NewMultiHostService(managerWith(map[string]container.ClientService{"h": svc}), time.Second).ListContainersForHost("h", nil)
	require.NoError(t, err)
	assert.True(t, svc.hadDeadline)
}

// A failed cluster list blames no host: web's hostsWithContainers keeps a
// restricted user's nodes on screen as offline only for nil and a bare error.
func TestListAllContainersClusterFailureIsWholeList(t *testing.T) {
	down := errors.New("apiserver unreachable")
	cluster := &clusterManager{listManager{clients: []container.ClientService{&containersService{err: down}}}}

	list, errs := NewMultiHostService(cluster, time.Second).ListAllContainers(nil)
	assert.Nil(t, list)
	require.Len(t, errs, 1)
	var unavailable *HostUnavailableError
	assert.NotErrorAs(t, errs[0], &unavailable)
}

// Two subscriptions on one ctx both hear about a node.
func TestSubscribeSharedContext(t *testing.T) {
	m := &K8sClientManager{
		hosts:           xsync.NewMap[string, container.Host](),
		hostSubscribers: xsync.NewMap[*hostSubscriber, struct{}](),
	}
	a, b := make(chan container.Host, 1), make(chan container.Host, 1)
	m.Subscribe(t.Context(), a)
	m.Subscribe(t.Context(), b)

	m.setHost(container.Host{ID: "worker-1"})
	assert.Equal(t, "worker-1", (<-a).ID)
	assert.Equal(t, "worker-1", (<-b).ID)
}
