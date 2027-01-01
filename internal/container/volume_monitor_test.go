package container

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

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

func TestVolumeMonitor_busyWriterIsCheckedEveryTenSeconds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		v := newVolumeMonitor(&Store{})
		c := &Container{ID: "1234", Mounts: []Mount{{Destination: "/data"}}}
		refreshes := 0
		for second := range uint64(60) {
			v.observe(c, ContainerStat{DiskWriteTotal: second * 5 * writeThresholdBytes})
			select {
			case id := <-v.queue:
				refreshes++
				v.pending.Delete(id)
				tracker, _ := v.trackers.Load(id)
				tracker.lastCheckNanos.Store(time.Now().UnixNano())
			default:
			}
			time.Sleep(time.Second)
		}
		assert.Equal(t, 6, refreshes)
	})
}
