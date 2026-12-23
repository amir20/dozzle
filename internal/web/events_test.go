package web

import (
	"context"
	"crypto/tls"
	"time"

	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/container/docker"
	"github.com/amir20/dozzle/internal/hostservice"
	"github.com/amir20/dozzle/internal/utils"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func Test_handler_streamEvents_happy(t *testing.T) {
	context, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(context, "GET", "/api/events/stream", nil)
	require.NoError(t, err, "NewRequest should not return an error.")

	mockedClient := new(MockedClient)

	mockedClient.On("ListContainers", mock.Anything, mock.Anything).Return([]container.Container{
		{ID: "1234", Name: "test", Image: "test", Host: "localhost"},
	}, nil)
	mockedClient.On("ContainerEvents", mock.Anything, mock.AnythingOfType("chan<- container.ContainerEvent")).Return(nil).Run(func(args mock.Arguments) {
		messages := args.Get(1).(chan<- container.ContainerEvent)

		time.Sleep(50 * time.Millisecond)
		messages <- container.ContainerEvent{
			Name:    "start",
			ActorID: "1234",
			Host:    "localhost",
		}
		messages <- container.ContainerEvent{
			Name:    "something-random",
			ActorID: "1234",
			Host:    "localhost",
		}
		time.Sleep(50 * time.Millisecond)
		cancel()
	})
	mockedClient.On("FindContainer", mock.Anything, "1234").Return(container.Container{
		ID:    "1234",
		Name:  "test",
		Image: "test",
		Stats: utils.NewRingBuffer[container.ContainerStat](300), // 300 seconds of stats
	}, nil)

	mockedClient.On("Host").Return(container.Host{
		ID: "localhost",
	})

	// This is needed so that the server is initialized for store
	manager := hostservice.NewRetriableClientManager(nil, nil, 3*time.Second, tls.Certificate{}, docker.NewService(mockedClient, container.ContainerLabels{}))
	multiHostService := hostservice.NewMultiHostService(manager, 3*time.Second)

	server := CreateServer(multiHostService, nil, Config{Base: "/", Authorization: Authorization{Provider: NONE}})

	handler := server.Handler
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)
	matchHTTPSnapshot(t, rr.Result())
	mockedClient.AssertExpectations(t)
}

// A k8s pod that cannot start (a bad image, no room on any node) only ever has a
// create event, so the dashboard has to show it from that.
func Test_handler_streamEvents_createdPod(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, "GET", "/api/events/stream", nil)
	require.NoError(t, err)

	pod := container.Container{ID: "shop:web:app", Name: "web/app", Host: "localhost", State: "created", FullyLoaded: true}
	mockedClient := new(MockedClient)
	mockedClient.On("ListContainers", mock.Anything, mock.Anything).Return([]container.Container{}, nil)
	mockedClient.On("ContainerEvents", mock.Anything, mock.AnythingOfType("chan<- container.ContainerEvent")).Return(nil).Run(func(args mock.Arguments) {
		messages := args.Get(1).(chan<- container.ContainerEvent)
		time.Sleep(50 * time.Millisecond)
		messages <- container.ContainerEvent{Name: "create", ActorID: pod.ID, Host: pod.Host, Container: &pod}
		time.Sleep(50 * time.Millisecond)
		cancel()
	})
	mockedClient.On("Host").Return(container.Host{ID: "localhost"})

	manager := hostservice.NewRetriableClientManager(nil, nil, 3*time.Second, tls.Certificate{}, docker.NewService(mockedClient, container.ContainerLabels{}))
	server := CreateServer(hostservice.NewMultiHostService(manager, 3*time.Second), nil, Config{Base: "/", Authorization: Authorization{Provider: NONE}})
	rr := httptest.NewRecorder()
	server.Handler.ServeHTTP(rr, req)

	_, changed, found := strings.Cut(rr.Body.String(), "event: containers-changed")
	require.True(t, found, "a created pod is sent")
	require.Contains(t, changed, pod.ID)
}

// Test_handler_streamEvents_filtered asserts that container-event for a container
// outside the caller's label scope is not forwarded. The mocked ListContainers
// only ever returns the in-scope container ("visible"), so the out-of-scope
// container ("secret") is never added to the visible set and its lifecycle event
// must be dropped. See GHSA-xcw9-qmmf-vqxj.
func Test_handler_streamEvents_filtered(t *testing.T) {
	context, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(context, "GET", "/api/events/stream", nil)
	require.NoError(t, err, "NewRequest should not return an error.")

	mockedClient := new(MockedClient)

	mockedClient.On("ListContainers", mock.Anything, mock.Anything).Return([]container.Container{
		{ID: "visible", Name: "visible", Image: "test", Host: "localhost"},
	}, nil)
	mockedClient.On("ContainerEvents", mock.Anything, mock.AnythingOfType("chan<- container.ContainerEvent")).Return(nil).Run(func(args mock.Arguments) {
		messages := args.Get(1).(chan<- container.ContainerEvent)

		time.Sleep(50 * time.Millisecond)
		// out-of-scope container: must be dropped
		messages <- container.ContainerEvent{
			Name:    "start",
			ActorID: "secret",
			Host:    "localhost",
		}
		// in-scope container: must be forwarded
		messages <- container.ContainerEvent{
			Name:    "start",
			ActorID: "visible",
			Host:    "localhost",
		}
		time.Sleep(50 * time.Millisecond)
		cancel()
	})

	mockedClient.On("FindContainer", mock.Anything, mock.Anything).Return(container.Container{
		ID:    "visible",
		Name:  "visible",
		Image: "test",
		Stats: utils.NewRingBuffer[container.ContainerStat](300),
	}, nil)

	mockedClient.On("Host").Return(container.Host{
		ID: "localhost",
	})

	manager := hostservice.NewRetriableClientManager(nil, nil, 3*time.Second, tls.Certificate{}, docker.NewService(mockedClient, container.ContainerLabels{}))
	multiHostService := hostservice.NewMultiHostService(manager, 3*time.Second)

	server := CreateServer(multiHostService, nil, Config{Base: "/", Authorization: Authorization{Provider: NONE}})

	handler := server.Handler
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)
	matchHTTPSnapshot(t, rr.Result())
	mockedClient.AssertExpectations(t)
}
