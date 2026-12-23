package k8s

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
)

type noStats struct{}

func (noStats) Start(context.Context) bool                                { return true }
func (noStats) Subscribe(context.Context, chan<- container.ContainerStat) {}
func (noStats) Stop()                                                     {}

// newTestService is a Service over an API server with one pod, whose log requests go
// to logs.
func newTestService(t *testing.T, pod corev1.Pod, logs http.HandlerFunc) *Service {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/log"):
			logs(w, r)
		case r.URL.Query().Get("watch") != "":
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		case strings.HasSuffix(r.URL.Path, "/pods/"+pod.Name):
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(pod)
		default:
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(corev1.PodList{Items: []corev1.Pod{pod}})
		}
	}))
	t.Cleanup(server.Close)
	clientset, err := kubernetes.NewForConfig(&rest.Config{Host: server.URL})
	require.NoError(t, err)
	client := newTestK8sClient(t)
	client.Clientset = clientset
	client.namespace = []string{""}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return &Service{client: client, store: container.NewStore(ctx, client, noStats{}, nil)}
}

func runningPod(name string, labels map[string]string) corev1.Pod {
	return corev1.Pod{
		Namespace: "shop", Name: name, Labels: labels,
		Spec: corev1.PodSpec{NodeName: "node-a", Containers: []corev1.Container{{Name: "app"}}},
		Status: corev1.PodStatus{Phase: corev1.PodRunning, ContainerStatuses: []corev1.ContainerStatus{{
			Name:  "app",
			State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{StartedAt: metav1.NewTime(time.Unix(1_700_000_000, 0))}},
		}}},
	}
}

// A follow the API server drops while the container runs on is opened again, from its
// last line: nothing twice, a line cut by the drop whole, and none skipped.
func TestStreamLogsReopensADroppedFollow(t *testing.T) {
	reopenWait = 10 * time.Millisecond
	t.Cleanup(func() { reopenWait = 3 * time.Second })

	var opens atomic.Int32
	service := newTestService(t, runningPod("web", nil), func(w http.ResponseWriter, r *http.Request) {
		switch opens.Add(1) {
		case 1:
			io.WriteString(w, "2026-01-01T00:00:00.100000000Z one\n2026-01-01T00:00:00.200000000Z two\n2026-01-01T00:00:00.300000000Z thr")
		case 2:
			http.Error(w, "api server is restarting", http.StatusServiceUnavailable)
		default:
			assert.Empty(t, r.URL.Query().Get("tailLines"), "a busy gap must not be cut short")
			io.WriteString(w, "2026-01-01T00:00:00.100000000Z one\n2026-01-01T00:00:00.200000000Z two\n2026-01-01T00:00:00.300000000Z three\n2026-01-01T00:00:00.310000000Z INFO four\n")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		}
	})

	c, err := service.FindContainer(t.Context(), "shop:web:app", nil)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(t.Context())
	events := make(chan *container.LogEvent, 10)
	done := make(chan error, 1)
	go func() { done <- service.StreamLogs(ctx, c, time.Time{}, container.STDALL, events) }()

	var got []string
	for len(got) < 4 {
		select {
		case e := <-events:
			got = append(got, e.RawMessage)
		case <-time.After(5 * time.Second):
			t.Fatalf("only got %v", got)
		}
	}
	assert.Equal(t, []string{"one", "two", "three", "INFO four"}, got)
	cancel()
	<-done
	assert.Empty(t, events)
}

// A run that is over is not followed again: the next run has its own start event.
func TestStreamLogsEndsWithTheRun(t *testing.T) {
	var opens atomic.Int32
	service := newTestService(t, runningPod("web", nil), func(w http.ResponseWriter, r *http.Request) {
		opens.Add(1)
		io.WriteString(w, "2026-01-01T00:00:00.1Z bye\n")
	})
	c, err := service.FindContainer(t.Context(), "shop:web:app", nil)
	require.NoError(t, err)
	c.StartedAt = c.StartedAt.Add(-time.Minute) // the store already has the next run

	err = service.StreamLogs(t.Context(), c, time.Time{}, container.STDALL, make(chan *container.LogEvent, 10))
	assert.ErrorIs(t, err, io.EOF)
	assert.EqualValues(t, 1, opens.Load())
}

// The kubelet can end a stream with an error of its own, which has no timestamp. Taken
// for the last line, it had the whole tail sent again on every reopen.
func TestStreamLogsReopensAfterAKubeletError(t *testing.T) {
	reopenWait = 10 * time.Millisecond
	t.Cleanup(func() { reopenWait = 3 * time.Second })

	var opens atomic.Int32
	var retried atomic.Int64 // when the last empty reopen came
	start := time.Now()
	service := newTestService(t, runningPod("web", nil), func(w http.ResponseWriter, r *http.Request) {
		if opens.Add(1) <= 5 {
			retried.Store(int64(time.Since(start)))
			io.WriteString(w, "2026-01-01T00:00:00.1Z one\nfailed to create fsnotify watcher: too many open files\n")
			return
		}
		io.WriteString(w, "2026-01-01T00:00:00.1Z one\n2026-01-01T00:00:00.2Z two\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	c, err := service.FindContainer(t.Context(), "shop:web:app", nil)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(t.Context())
	events := make(chan *container.LogEvent, 100)
	var stream sync.WaitGroup
	stream.Go(func() { service.StreamLogs(ctx, c, time.Time{}, container.STDALL, events) })
	defer stream.Wait()
	defer cancel()

	var got []string
	require.Eventually(t, func() bool {
		select {
		case e := <-events:
			got = append(got, e.RawMessage)
		default:
		}
		return len(got) > 0 && strings.Contains(got[len(got)-1], "two")
	}, 5*time.Second, time.Millisecond)
	assert.Greater(t, time.Duration(retried.Load()), 140*time.Millisecond, "waits 10, 20, 40 and 80ms")
	// The first line with the error grouped under it, then the new line.
	assert.Len(t, got, 2, "%q", got)
}

// After an outage the store can still show the old run while the API serves the next.
func TestStreamLogsDoesNotFollowTheNextRun(t *testing.T) {
	reopenWait = 10 * time.Millisecond
	t.Cleanup(func() { reopenWait = 3 * time.Second })

	next := runningPod("web", nil)
	service := newTestService(t, next, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "2026-01-01T00:00:00.1Z bye\n")
	})
	// The store's copy is one run behind.
	old := runningPod("web", nil)
	old.Status.ContainerStatuses[0].State.Running.StartedAt = metav1.NewTime(time.Unix(1_600_000_000, 0))
	service.store = container.NewStore(t.Context(), &Client{Clientset: k8sfake.NewSimpleClientset(&old), namespace: []string{""}}, noStats{}, nil)
	c, err := service.FindContainer(t.Context(), "shop:web:app", nil)
	require.NoError(t, err)

	events := make(chan *container.LogEvent, 10)
	assert.ErrorIs(t, service.StreamLogs(t.Context(), c, time.Time{}, container.STDALL, events), io.EOF)
	assert.Len(t, events, 1)
}

// Labels are an access check: they are matched in memory, on both paths.
func TestServiceHidesContainersOutsideTheLabels(t *testing.T) {
	service := newTestService(t, runningPod("web", map[string]string{"team": "a"}), nil)

	for team, visible := range map[string]bool{"a": true, "b": false} {
		labels := container.ContainerLabels{"team": {team}}
		list, err := service.ListContainers(t.Context(), labels)
		require.NoError(t, err)
		_, err = service.FindContainer(t.Context(), "shop:web:app", labels)
		if visible {
			assert.Len(t, list, 1)
			assert.NoError(t, err)
		} else {
			assert.Empty(t, list)
			assert.ErrorIs(t, err, container.ErrContainerNotFound)
		}
	}
}

// In CrashLoopBackOff the API serves the last run for both the current and the
// previous request, so every line came back twice.
func TestLogsBetweenDatesReadsACrashLoopOnce(t *testing.T) {
	const run = "2026-01-01T00:00:00.1Z boot\n2026-01-01T00:00:00.2Z crash\n"
	service := newTestService(t, runningPod("web", nil), func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, run) })
	stream, err := service.client.ContainerLogsBetweenDates(t.Context(), "shop:web:app", time.Time{}, time.Time{}, container.STDALL)
	require.NoError(t, err)
	defer stream.Close()
	got, err := io.ReadAll(stream)
	require.NoError(t, err)
	assert.Equal(t, run, string(got))
}

func TestContainerActionsRefusesAFinishedJob(t *testing.T) {
	isController := true
	pod := runningPod("report", nil)
	pod.OwnerReferences = []metav1.OwnerReference{{APIVersion: "batch/v1", Kind: "Job", Name: "report", Controller: &isController}}
	pod.Status.Phase = corev1.PodSucceeded
	client := newTestK8sClient(t)
	client.Clientset = k8sfake.NewSimpleClientset(&pod)

	assert.ErrorIs(t, client.ContainerActions(t.Context(), container.Restart, "shop:report:app"), errors.ErrUnsupported)
	_, err := client.Clientset.CoreV1().Pods("shop").Get(t.Context(), "report", metav1.GetOptions{})
	assert.NoError(t, err, "the pod and its logs must stay")
}

// A refused exec must reach the terminal, and a key pressed after it must fail instead
// of blocking the session.
func TestExecRefusalEndsTheSession(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "pods/exec is forbidden", http.StatusForbidden)
	}))
	defer server.Close()
	config := &rest.Config{Host: server.URL}
	clientset, err := kubernetes.NewForConfig(config)
	require.NoError(t, err)
	client := &Client{Clientset: clientset, config: config}

	session, err := client.ContainerExec(t.Context(), "shop:web:app", []string{"sh"})
	require.NoError(t, err)
	out, err := io.ReadAll(session.Reader)
	require.NoError(t, err)
	assert.Contains(t, string(out), "forbidden")
	_, err = session.Writer.Write([]byte("x"))
	assert.ErrorIs(t, err, io.ErrClosedPipe)
}
