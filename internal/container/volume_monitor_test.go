package container

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/puzpuzpuz/xsync/v4"
	"github.com/stretchr/testify/assert"
)

func TestVolumeMonitor_refreshSkipsFileMounts(t *testing.T) {
	client := new(mockedClient)
	client.On("Host").Return(Host{ID: "localhost"})
	store := &Store{
		client:      client,
		containers:  xsync.NewMap[string, *Container](),
		subscribers: xsync.NewMap[context.Context, *eventSubscriber](),
	}

	dir := t.TempDir()
	file := filepath.Join(dir, "docker.sock")
	assert.NoError(t, os.WriteFile(file, nil, 0o600))

	c := loadedContainer("1234", "running")
	c.Mounts = []Mount{
		{Type: "bind", Source: dir, Destination: "/data"},
		{Type: "bind", Source: file, Destination: "/var/run/docker.sock"},
	}
	store.containers.Store(c.ID, &c)

	newVolumeMonitor(store).refresh(c.ID)

	got, _ := store.containers.Load(c.ID)
	assert.True(t, got.MountStats["/data"].Available, "a directory mount should report free space")
	assert.False(t, got.MountStats["/var/run/docker.sock"].Available, "a file or socket mount should not report free space")
}
