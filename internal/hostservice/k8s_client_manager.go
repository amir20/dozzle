package hostservice

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/container/k8s"
	"github.com/puzpuzpuz/xsync/v4"
	"github.com/rs/zerolog/log"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	coreinformers "k8s.io/client-go/informers/core/v1"
	"k8s.io/client-go/tools/cache"
)

// K8sClientManager is the ClientManager for k8s mode: one client serves the
// whole cluster, and each node is a host.
type K8sClientManager struct {
	service         *k8s.Service
	hosts           *xsync.Map[string, container.Host] // node name -> host
	hostSubscribers *xsync.Map[*hostSubscriber, struct{}]
}

func NewK8sClientManager(client *k8s.Client, filter container.ContainerLabels) (*K8sClientManager, error) {
	nodes, err := client.Clientset.CoreV1().Nodes().List(context.Background(), metav1.ListOptions{})
	if err != nil {
		return nil, err
	}

	if len(nodes.Items) == 0 {
		return nil, fmt.Errorf("nodes not found")
	}

	m := &K8sClientManager{
		service:         k8s.NewService(client, filter),
		hosts:           xsync.NewMap[string, container.Host](),
		hostSubscribers: xsync.NewMap[*hostSubscriber, struct{}](),
	}
	m.service.NodeHost = m.hosts.Load
	for _, node := range nodes.Items {
		m.hosts.Store(node.Name, nodeToHost(&node))
	}

	go m.watchNodes(context.Background(), client)

	return m, nil
}

func nodeToHost(node *corev1.Node) container.Host {
	available := false
	for _, condition := range node.Status.Conditions {
		if condition.Type == corev1.NodeReady {
			available = condition.Status == corev1.ConditionTrue
		}
	}
	return container.Host{
		ID:            node.Name,
		Name:          node.Name,
		MemTotal:      node.Status.Capacity.Memory().Value(),
		NCPU:          int(node.Status.Capacity.Cpu().Value()),
		DockerVersion: node.Status.NodeInfo.ContainerRuntimeVersion,
		Type:          "k8s",
		Available:     available,
	}
}

// watchNodes keeps the host list current. Nodes were listed once at startup, so on
// an autoscaling cluster a pod scheduled onto a node added later belonged to a host
// the UI had never heard of, and a node that went away still looked healthy.
func (m *K8sClientManager) watchNodes(ctx context.Context, client *k8s.Client) {
	informer := coreinformers.NewNodeInformer(client.Clientset, 0, cache.Indexers{})

	upsert := func(obj any) {
		if node, ok := obj.(*corev1.Node); ok {
			m.setHost(nodeToHost(node))
		}
	}
	_, err := informer.AddEventHandlerWithOptions(cache.ResourceEventHandlerFuncs{
		AddFunc:    func(obj any) { upsert(obj) },
		UpdateFunc: func(_, obj any) { upsert(obj) },
		DeleteFunc: func(obj any) {
			if tombstone, ok := obj.(cache.DeletedFinalStateUnknown); ok {
				obj = tombstone.Obj
			}
			if node, ok := obj.(*corev1.Node); ok {
				host := nodeToHost(node)
				host.Available, host.Removed = false, true
				m.hosts.Delete(host.ID)
				m.publish(host)
			}
		},
	}, cache.HandlerOptions{})
	if err != nil {
		log.Error().Err(err).Msg("could not watch kubernetes nodes")
		return
	}
	informer.RunWithContext(ctx)
}

// setHost records a host and tells subscribers, but only when something they can see
// changed: nodes report status every few seconds with nothing new in it.
func (m *K8sClientManager) setHost(host container.Host) {
	// DeepEqual, not ==: Host carries a Disks slice, so it is no longer comparable.
	if previous, ok := m.hosts.Load(host.ID); ok && reflect.DeepEqual(previous, host) {
		return
	}
	m.hosts.Store(host.ID, host)
	m.publish(host)
}

func (m *K8sClientManager) publish(host container.Host) {
	// Bounded, so one SSE client that is not reading cannot stall the node informer for
	// everyone. A dropped update only leaves that client with a stale host until reload.
	timeout := time.After(250 * time.Millisecond)
	m.hostSubscribers.Range(func(sub *hostSubscriber, _ struct{}) bool {
		select {
		case sub.channel <- host:
		case <-sub.ctx.Done():
			m.hostSubscribers.Delete(sub)
		case <-timeout:
			log.Warn().Str("host", host.ID).Msg("subscriber is not reading host updates, dropping update")
		}
		return true
	})
}

// Find answers every id with the one cluster client, known node or not: a pod
// can land on a node the informer has not reported yet.
func (m *K8sClientManager) Find(string) (container.ClientService, bool) {
	return m.service, true
}

func (m *K8sClientManager) List() []container.ClientService {
	return []container.ClientService{m.service}
}

// RetryAndList has nothing to retry: k8s mode has no agents.
func (m *K8sClientManager) RetryAndList() ([]container.ClientService, []error) {
	return m.List(), nil
}

// Subscribe keys each call by its own subscriber, not its ctx: two subscriptions
// sharing a ctx would otherwise replace each other's channel.
func (m *K8sClientManager) Subscribe(ctx context.Context, channel chan<- container.Host) {
	sub := &hostSubscriber{ctx: ctx, channel: channel}
	m.hostSubscribers.Store(sub, struct{}{})
	go func() {
		<-ctx.Done()
		m.hostSubscribers.Delete(sub)
	}()
}

func (m *K8sClientManager) Hosts(context.Context) []container.Host {
	hosts := make([]container.Host, 0, m.hosts.Size())
	m.hosts.Range(func(_ string, host container.Host) bool {
		hosts = append(hosts, host)
		return true
	})
	slices.SortFunc(hosts, func(a, b container.Host) int { return strings.Compare(a.Name, b.Name) })
	return hosts
}

func (m *K8sClientManager) LocalClientServices() []container.ClientService {
	return m.List()
}

// servesManyHosts marks a manager whose one client lists every host's
// containers, so MultiHostService narrows a per-host listing itself.
func (m *K8sClientManager) servesManyHosts() {}

// ErrWorkloadNotFound means none of the workload's pods are visible to the caller.
var ErrWorkloadNotFound = errors.New("workload not found")

type workloadRestarter interface {
	RolloutRestart(ctx context.Context, namespace, kind, name string) error
}

// RolloutRestart restarts a workload only if the caller can see at least one of its
// pods, so a label filter that hides a workload also keeps it from being restarted.
// With actionLabels (a user's action_filters), that pod must match them too. Outside
// k8s no container carries the owner labels, so nothing is ever found.
func (m *MultiHostService) RolloutRestart(ctx context.Context, namespace, kind, name string, labels, actionLabels container.ContainerLabels) error {
	var restarter workloadRestarter
	for _, client := range m.manager.List() {
		if r, ok := client.(workloadRestarter); ok {
			restarter = r
			break
		}
	}
	if restarter == nil {
		return ErrWorkloadNotFound
	}
	containers, errs := m.ListAllContainers(labels)
	if !workloadVisible(withinActionLabels(containers, actionLabels), namespace, kind, name) {
		if len(errs) > 0 {
			return errors.Join(errs...)
		}
		return ErrWorkloadNotFound
	}
	return restarter.RolloutRestart(ctx, namespace, kind, name)
}

// workloadVisible matches any link in the owner chain, not only its top: an
// operator's custom resource can own the StatefulSet that owns the pod.
func workloadVisible(containers []container.Container, namespace, kind, name string) bool {
	return slices.ContainsFunc(containers, func(c container.Container) bool {
		if c.Labels["@k8s.namespace"] != namespace {
			return false
		}
		count, _ := strconv.Atoi(c.Labels["@k8s.owner.count"])
		for i := range count {
			prefix := fmt.Sprintf("@k8s.owner.%d.", i)
			if c.Labels[prefix+"kind"] == kind && c.Labels[prefix+"name"] == name {
				return true
			}
		}
		return false
	})
}
