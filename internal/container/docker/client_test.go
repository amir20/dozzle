package docker

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/amir20/dozzle/internal/container"

	"testing"

	"net/netip"

	"github.com/moby/moby/api/types/build"
	docker "github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/system"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

type mockedProxy struct {
	mock.Mock
	CLI
}

func (m *mockedProxy) ContainerList(context.Context, client.ContainerListOptions) (client.ContainerListResult, error) {
	args := m.Called()
	containers, ok := args.Get(0).([]docker.Summary)
	if !ok && args.Get(0) != nil {
		panic("containers is not of type []docker.Summary")
	}
	return client.ContainerListResult{Items: containers}, args.Error(1)
}

func (m *mockedProxy) DiskUsage(_ context.Context, options client.DiskUsageOptions) (client.DiskUsageResult, error) {
	args := m.Called(options)
	return args.Get(0).(client.DiskUsageResult), args.Error(1)
}

func (m *mockedProxy) ContainerLogs(ctx context.Context, id string, options client.ContainerLogsOptions) (client.ContainerLogsResult, error) {
	args := m.Called(ctx, id, options)
	reader, ok := args.Get(0).(io.ReadCloser)
	if !ok && args.Get(0) != nil {
		panic("reader is not of type io.ReadCloser")
	}
	return reader, args.Error(1)
}

func (m *mockedProxy) ContainerInspect(ctx context.Context, containerID string, _ client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	args := m.Called(ctx, containerID)
	return client.ContainerInspectResult{Container: args.Get(0).(docker.InspectResponse)}, args.Error(1)
}

func (m *mockedProxy) ContainerStats(ctx context.Context, containerID string, options client.ContainerStatsOptions) (client.ContainerStatsResult, error) {
	_ = ctx
	_ = containerID
	_ = options
	return client.ContainerStatsResult{}, nil
}

func (m *mockedProxy) ContainerStart(ctx context.Context, containerID string, options client.ContainerStartOptions) (client.ContainerStartResult, error) {

	args := m.Called(ctx, containerID, options)
	return client.ContainerStartResult{}, args.Error(0)
}

func (m *mockedProxy) ContainerStop(ctx context.Context, containerID string, options client.ContainerStopOptions) (client.ContainerStopResult, error) {
	args := m.Called(ctx, containerID, options)
	return client.ContainerStopResult{}, args.Error(0)
}

func (m *mockedProxy) ContainerRestart(ctx context.Context, containerID string, options client.ContainerRestartOptions) (client.ContainerRestartResult, error) {

	args := m.Called(ctx, containerID, options)
	return client.ContainerRestartResult{}, args.Error(0)
}

func (m *mockedProxy) ImageInspect(ctx context.Context, imageID string, opts ...client.ImageInspectOption) (client.ImageInspectResult, error) {
	args := m.Called(ctx, imageID)
	return args.Get(0).(client.ImageInspectResult), args.Error(1)
}

func (m *mockedProxy) ContainerCreate(ctx context.Context, options client.ContainerCreateOptions) (client.ContainerCreateResult, error) {
	args := m.Called(ctx, options)
	return args.Get(0).(client.ContainerCreateResult), args.Error(1)
}

func (m *mockedProxy) ContainerRemove(ctx context.Context, containerID string, options client.ContainerRemoveOptions) (client.ContainerRemoveResult, error) {
	args := m.Called(ctx, containerID, options)
	return client.ContainerRemoveResult{}, args.Error(0)
}

func (m *mockedProxy) NetworkConnect(ctx context.Context, networkID string, options client.NetworkConnectOptions) (client.NetworkConnectResult, error) {
	args := m.Called(ctx, networkID, options)
	return client.NetworkConnectResult{}, args.Error(0)
}

type statsProxy struct {
	CLI
	frames string
}

func (p statsProxy) ContainerStats(context.Context, string, client.ContainerStatsOptions) (client.ContainerStatsResult, error) {
	return client.ContainerStatsResult{Body: io.NopCloser(strings.NewReader(p.frames))}, nil
}

func Test_dockerClient_ContainerStats_skipsFirstFrameWithoutPreviousCPU(t *testing.T) {
	c := &Client{cli: statsProxy{frames: `
		{"cpu_stats":{"cpu_usage":{"total_usage":500},"system_cpu_usage":1000,"online_cpus":1},"precpu_stats":{"cpu_usage":{"total_usage":0}}}
		{"cpu_stats":{"cpu_usage":{"total_usage":510},"system_cpu_usage":1100,"online_cpus":1},"precpu_stats":{"cpu_usage":{"total_usage":500},"system_cpu_usage":1000}}`}}

	stats := make(chan container.ContainerStat, 2)
	require.ErrorIs(t, c.ContainerStats(t.Context(), "abc", stats), io.EOF)
	close(stats)

	var cpu []float64
	for stat := range stats {
		cpu = append(cpu, stat.CPUPercent)
	}
	assert.Equal(t, []float64{10}, cpu)
}

func Test_dockerClient_ListContainers_null(t *testing.T) {
	proxy := new(mockedProxy)
	proxy.On("ContainerList", mock.Anything, mock.Anything).Return(nil, nil)
	client := &Client{cli: proxy, host: container.Host{ID: "localhost"}, info: system.Info{}}

	list, err := client.ListContainers(context.Background(), container.ContainerLabels{})
	assert.Empty(t, list, "list should be empty")
	require.NoError(t, err, "error should not return an error.")

	proxy.AssertExpectations(t)
}

func Test_dockerClient_ListContainers_error(t *testing.T) {
	proxy := new(mockedProxy)
	proxy.On("ContainerList", mock.Anything, mock.Anything).Return(nil, errors.New("test"))
	client := &Client{cli: proxy, host: container.Host{ID: "localhost"}, info: system.Info{}}

	list, err := client.ListContainers(context.Background(), container.ContainerLabels{})
	assert.Nil(t, list, "list should be nil")
	require.Error(t, err, "test.")

	proxy.AssertExpectations(t)
}

func Test_dockerClient_ListContainers_happy(t *testing.T) {
	containers := []docker.Summary{
		{
			ID:    "abcdefghijklmnopqrst",
			Names: []string{"/z_test_container"},
		},
		{
			ID:    "1234567890_abcxyzdef",
			Names: []string{"/a_test_container"},
		},
	}

	proxy := new(mockedProxy)
	proxy.On("ContainerList", mock.Anything, mock.Anything).Return(containers, nil)
	client := &Client{cli: proxy, host: container.Host{ID: "localhost"}, info: system.Info{}}

	list, err := client.ListContainers(context.Background(), container.ContainerLabels{})
	require.NoError(t, err, "error should not return an error.")

	Ids := []string{"1234567890_a", "abcdefghijkl"}
	for i, container := range list {
		assert.Equal(t, container.ID, Ids[i])
	}

	proxy.AssertExpectations(t)
}

type listRecorder struct {
	CLI
	items   []docker.Summary
	options client.ContainerListOptions
}

func (r *listRecorder) ContainerList(_ context.Context, options client.ContainerListOptions) (client.ContainerListResult, error) {
	r.options = options
	return client.ContainerListResult{Items: r.items}, nil
}

func Test_dockerClient_ListContainers_labelFilters(t *testing.T) {
	summary := func(name string, labels map[string]string) docker.Summary {
		return docker.Summary{ID: name + "-0123456789", Names: []string{"/" + name}, Labels: labels}
	}
	items := []docker.Summary{
		summary("a", map[string]string{"team": "a", "color": "red"}),
		summary("b", map[string]string{"team": "b", "color": "red"}),
		summary("c", map[string]string{"team": "c", "color": "red"}),
	}

	tests := []struct {
		name       string
		filter     string
		wantDaemon client.Filters
		want       []string
	}{
		{
			name:       "repeated key matches any value",
			filter:     "label=team=a,label=team=b",
			wantDaemon: make(client.Filters).Add("label", "team"),
			want:       []string{"a", "b"},
		},
		{
			name:       "other labels still go to the daemon",
			filter:     "label=team=a,label=team=b,label=color=red",
			wantDaemon: make(client.Filters).Add("label", "team", "color=red"),
			want:       []string{"a", "b"},
		},
		{
			name:       "different keys pass through untouched",
			filter:     "label=team=a,label=color=red",
			wantDaemon: make(client.Filters).Add("label", "team=a", "color=red"),
			want:       []string{"a", "b", "c"},
		},
		{
			name:       "other filter keys pass through untouched",
			filter:     "name=a,name=b",
			wantDaemon: make(client.Filters).Add("name", "a", "b"),
			want:       []string{"a", "b", "c"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			filter, err := container.ParseContainerFilter(tt.filter)
			require.NoError(t, err)

			recorder := &listRecorder{items: slices.Clone(items)}
			dockerClient := &Client{cli: recorder, host: container.Host{ID: "localhost"}, info: system.Info{}}

			list, err := dockerClient.ListContainers(t.Context(), filter)
			require.NoError(t, err)

			names := make([]string, 0, len(list))
			for _, c := range list {
				names = append(names, c.Name)
			}
			assert.Equal(t, tt.want, names)
			assert.Equal(t, tt.wantDaemon, recorder.options.Filters)
		})
	}
}

func Test_dockerClient_ContainerLogs_happy(t *testing.T) {
	id := "123456"

	proxy := new(mockedProxy)
	expected := "INFO Testing logs..."
	b := make([]byte, 8)

	binary.BigEndian.PutUint32(b[4:], uint32(len(expected)))
	b = append(b, []byte(expected)...)

	reader := io.NopCloser(bytes.NewReader(b))
	since := time.Date(2021, time.January, 1, 0, 0, 0, 0, time.UTC)
	options := client.ContainerLogsOptions{
		ShowStdout: true,
		ShowStderr: true,
		Follow:     true,
		Tail:       "100",
		Timestamps: true,
		Since:      "2020-12-31T23:59:59.95Z"}
	proxy.On("ContainerLogs", mock.Anything, id, options).Return(reader, nil)

	client := &Client{cli: proxy, host: container.Host{ID: "localhost"}, info: system.Info{}}
	logReader, _ := client.ContainerLogs(context.Background(), id, since, container.STDALL)

	actual, _ := io.ReadAll(logReader)
	assert.Equal(t, string(b), string(actual), "message doesn't match expected")
	proxy.AssertExpectations(t)
}

func Test_dockerClient_ContainerLogs_error(t *testing.T) {
	id := "123456"
	proxy := new(mockedProxy)

	proxy.On("ContainerLogs", mock.Anything, id, mock.Anything).Return(nil, errors.New("test"))

	client := &Client{cli: proxy, host: container.Host{ID: "localhost"}, info: system.Info{}}

	reader, err := client.ContainerLogs(context.Background(), id, time.Time{}, container.STDALL)

	assert.Nil(t, reader, "reader should be nil")
	assert.Error(t, err, "error should have been returned")
	proxy.AssertExpectations(t)
}

func Test_dockerClient_FindContainer_happy(t *testing.T) {
	proxy := new(mockedProxy)

	state := &docker.State{Status: "running", StartedAt: time.Now().Format(time.RFC3339Nano)}

	json := docker.InspectResponse{
		ID:         "abcdefghijklmnopqrst",
		State:      state,
		HostConfig: &docker.HostConfig{},
		Config:     &docker.Config{Tty: false},
	}
	proxy.On("ContainerInspect", mock.Anything, "abcdefghijkl").Return(json, nil)

	client := &Client{cli: proxy, host: container.Host{ID: "localhost"}, info: system.Info{}}

	container, err := client.FindContainer(context.Background(), "abcdefghijkl")
	require.NoError(t, err, "error should not be thrown")

	assert.Equal(t, container.ID, "abcdefghijkl")

	proxy.AssertExpectations(t)
}

func Test_dockerClient_FindContainer_error(t *testing.T) {
	proxy := new(mockedProxy)
	proxy.On("ContainerInspect", mock.Anything, "not_valid").Return(docker.InspectResponse{}, errors.New("not found"))
	client := &Client{cli: proxy, host: container.Host{ID: "localhost"}, info: system.Info{}}

	_, err := client.FindContainer(context.Background(), "not_valid")
	require.Error(t, err, "error should be thrown")

	proxy.AssertExpectations(t)
}

func Test_dockerClient_ContainerSizes(t *testing.T) {
	proxy := new(mockedProxy)
	proxy.On("ContainerList", mock.Anything, mock.Anything).Return([]docker.Summary{
		{ID: "abcdefghijklmnopqrst", SizeRw: 2048},
		{ID: "1234567890_abcxyzdef"},
	}, nil)
	client := &Client{cli: proxy, host: container.Host{ID: "localhost"}, layerSizesCheap: true}

	sizes, err := client.ContainerSizes(context.Background())
	require.NoError(t, err)
	assert.Equal(t, map[string]int64{"abcdefghijkl": 2048, "1234567890_a": 0}, sizes, "keyed by the short ID the store uses")
}

func (m *mockedProxy) ContainerPrune(_ context.Context, opts client.ContainerPruneOptions) (client.ContainerPruneResult, error) {
	args := m.Called(opts)
	return client.ContainerPruneResult{Report: docker.PruneReport{SpaceReclaimed: args.Get(0).(uint64)}}, args.Error(1)
}

func (m *mockedProxy) ImagePrune(_ context.Context, opts client.ImagePruneOptions) (client.ImagePruneResult, error) {
	args := m.Called(opts)
	return client.ImagePruneResult{Report: image.PruneReport{SpaceReclaimed: args.Get(0).(uint64)}}, args.Error(1)
}

func (m *mockedProxy) VolumePrune(_ context.Context, opts client.VolumePruneOptions) (client.VolumePruneResult, error) {
	args := m.Called(opts)
	return client.VolumePruneResult{Report: volume.PruneReport{SpaceReclaimed: args.Get(0).(uint64)}}, args.Error(1)
}

func (m *mockedProxy) BuildCachePrune(_ context.Context, opts client.BuildCachePruneOptions) (client.BuildCachePruneResult, error) {
	args := m.Called(opts)
	return client.BuildCachePruneResult{Report: build.CachePruneReport{SpaceReclaimed: args.Get(0).(uint64)}}, args.Error(1)
}

// Every kind is widened to all that is unused, so the prune frees what Reclaimable
// counts, and containers go first so the images and volumes they held go too.
func Test_dockerClient_Prune(t *testing.T) {
	proxy := new(mockedProxy)
	var order []string
	track := func(name string) func(mock.Arguments) { return func(mock.Arguments) { order = append(order, name) } }
	proxy.On("ContainerPrune", client.ContainerPruneOptions{Filters: make(client.Filters).Add("label!", "dev.dozzle.keep=true")}).Return(uint64(1), nil).Run(track("containers"))
	proxy.On("ImagePrune", client.ImagePruneOptions{Filters: make(client.Filters).Add("dangling", "false")}).Return(uint64(10), nil).Run(track("images"))
	proxy.On("VolumePrune", client.VolumePruneOptions{All: true}).Return(uint64(100), nil).Run(track("volumes"))
	proxy.On("BuildCachePrune", client.BuildCachePruneOptions{All: true}).Return(uint64(1000), nil).Run(track("build cache"))
	client := &Client{cli: proxy, host: container.Host{ID: "localhost"}}

	result, err := client.Prune(context.Background(), container.PruneOptions{Images: true, Volumes: true, Containers: true, BuildCache: true})

	require.NoError(t, err)
	assert.Equal(t, uint64(1111), result.SpaceReclaimed)
	assert.Equal(t, []string{"containers", "images", "volumes", "build cache"}, order)
}

func Test_dockerClient_PruneOnlyPicked(t *testing.T) {
	proxy := new(mockedProxy)
	proxy.On("ImagePrune", mock.Anything).Return(uint64(10), nil)
	client := &Client{cli: proxy, host: container.Host{ID: "localhost"}}

	result, err := client.Prune(context.Background(), container.PruneOptions{Images: true})

	require.NoError(t, err)
	assert.Equal(t, uint64(10), result.SpaceReclaimed)
	proxy.AssertNotCalled(t, "VolumePrune", mock.Anything)
	proxy.AssertNotCalled(t, "ContainerPrune", mock.Anything)
	proxy.AssertNotCalled(t, "BuildCachePrune", mock.Anything)
}

// A failure stops the run and keeps what was freed before it.
func Test_dockerClient_PruneStopsAtError(t *testing.T) {
	proxy := new(mockedProxy)
	proxy.On("ContainerPrune", mock.Anything).Return(uint64(5), nil)
	proxy.On("ImagePrune", mock.Anything).Return(uint64(0), errors.New("boom"))
	client := &Client{cli: proxy, host: container.Host{ID: "localhost"}}

	result, err := client.Prune(context.Background(), container.PruneOptions{Images: true, Containers: true, BuildCache: true})

	assert.ErrorContains(t, err, "pruning images")
	assert.Equal(t, uint64(5), result.SpaceReclaimed)
	proxy.AssertNotCalled(t, "BuildCachePrune", mock.Anything)
}

func Test_dockerClient_DiskUsage(t *testing.T) {
	proxy := new(mockedProxy)
	proxy.On("DiskUsage", mock.MatchedBy(func(o client.DiskUsageOptions) bool { return o.BuildCache })).Return(client.DiskUsageResult{
		Images:     client.ImagesDiskUsage{TotalCount: 30, ActiveCount: 12, Reclaimable: 4 << 30},
		BuildCache: client.BuildCacheDiskUsage{Reclaimable: 7},
		Volumes: client.VolumesDiskUsage{Items: []volume.Volume{
			{Name: "clickhouse_data", UsageData: &volume.UsageData{Size: 23 << 30, RefCount: 1}},
			{Name: "shared", UsageData: &volume.UsageData{Size: 10, RefCount: 2}},
			{Name: "plugin", UsageData: &volume.UsageData{Size: -1, RefCount: 1}},
			{Name: "orphan", UsageData: &volume.UsageData{Size: 99, RefCount: 0}},
			{Name: "orphan-empty", UsageData: &volume.UsageData{Size: 0, RefCount: 0}},
			{Name: "orphan-plugin", UsageData: &volume.UsageData{Size: -1, RefCount: 0}},
		}},
	}, nil)
	proxy.On("ContainerList", mock.Anything, mock.Anything).Return([]docker.Summary{
		{ID: "abcdefghijklmnopqrst", State: "exited", Mounts: []docker.MountPoint{
			{Type: mount.TypeVolume, Name: "clickhouse_data", Destination: "/var/lib/clickhouse"},
			{Type: mount.TypeVolume, Name: "shared", Destination: "/shared"},
			{Type: mount.TypeVolume, Name: "plugin", Destination: "/remote"},
			{Type: mount.TypeBind, Source: "/data/pg", Destination: "/var/lib/postgresql/data"},
		}},
		{ID: "1234567890_abcxyzdef", Mounts: []docker.MountPoint{
			{Type: mount.TypeVolume, Name: "shared", Destination: "/shared"},
		}},
	}, nil)
	client := &Client{cli: proxy, host: container.Host{ID: "localhost"}, layerSizesCheap: true}

	usage, err := client.DiskUsage(context.Background())
	require.NoError(t, err)
	assert.Equal(t, map[string][]container.VolumeUsage{
		"abcdefghijkl": {
			{Name: "clickhouse_data", Destination: "/var/lib/clickhouse", Size: 23 << 30, Links: 1},
			{Name: "shared", Destination: "/shared", Size: 10, Links: 2},
		},
		"1234567890_a": {{Name: "shared", Destination: "/shared", Size: 10, Links: 2}},
	}, usage.Volumes, "bind mounts and volumes the driver cannot size are left out")
	assert.Equal(t, container.Reclaimable{
		Images: 18, ImagesSize: 4 << 30,
		// a volume the driver cannot size is neither counted nor sized
		Volumes: 2, VolumesSize: 99,
		BuildCacheSize: 7,
	}, usage.Reclaimable, "stopped containers are left to the store")
}

func Test_dockerClient_ListReclaimable(t *testing.T) {
	proxy := new(mockedProxy)
	proxy.On("DiskUsage", mock.MatchedBy(func(o client.DiskUsageOptions) bool { return o.Images && o.Volumes && o.Verbose })).Return(client.DiskUsageResult{
		Images: client.ImagesDiskUsage{Items: []image.Summary{
			{ID: "sha256:used", RepoTags: []string{"nginx:latest"}, Size: 100, Containers: 1},
			{ID: "sha256:old", RepoTags: []string{"postgres:15"}, Size: 400, SharedSize: 100},
			{ID: "sha256:dangling", RepoTags: []string{"<none>:<none>"}, Size: 50, SharedSize: -1},
			{ID: "sha256:big", RepoTags: []string{"app:1", "app:latest"}, Size: 900},
			{ID: "sha256:untagged", Size: 20},
		}},
		Volumes: client.VolumesDiskUsage{Items: []volume.Volume{
			{Name: "mounted", UsageData: &volume.UsageData{Size: 10, RefCount: 1}},
			{Name: "orphan", CreatedAt: "2026-01-02T03:04:05Z", UsageData: &volume.UsageData{Size: 99}},
			{Name: "orphan-plugin", UsageData: &volume.UsageData{Size: -1}},
			{Name: "no-usage"},
		}},
	}, nil)
	client := &Client{cli: proxy, host: container.Host{ID: "localhost"}}

	items, err := client.ListReclaimable(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []container.ReclaimableImage{
		{ID: "sha256:big", Tags: []string{"app:1", "app:latest"}, Size: 900},
		// shared layers stay when it goes
		{ID: "sha256:old", Tags: []string{"postgres:15"}, Size: 300},
		{ID: "sha256:dangling", Tags: []string{}, Size: 50},
		// never null, the frontend reads tags[0]
		{ID: "sha256:untagged", Tags: []string{}, Size: 20},
	}, items.Images)
	assert.Equal(t, []container.ReclaimableVolume{
		{Name: "orphan", Size: 99, Created: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)},
		// prune takes it even though the driver cannot size it
		{Name: "orphan-plugin", Size: -1},
	}, items.Volumes)
}

func Test_dockerClient_DiskUsageSkipsBuildCacheOnFullWalkDrivers(t *testing.T) {
	proxy := new(mockedProxy)
	proxy.On("DiskUsage", mock.MatchedBy(func(o client.DiskUsageOptions) bool {
		return o.Volumes && o.Images && !o.BuildCache
	})).Return(client.DiskUsageResult{}, nil)
	proxy.On("ContainerList", mock.Anything, mock.Anything).Return([]docker.Summary{}, nil)
	client := &Client{cli: proxy, host: container.Host{ID: "localhost"}}

	_, err := client.DiskUsage(context.Background())
	require.NoError(t, err)
	proxy.AssertExpectations(t)
}

func Test_dockerClient_ContainerSize(t *testing.T) {
	size := int64(4096)
	proxy := new(mockedProxy)
	proxy.On("ContainerInspect", mock.Anything, "measured").Return(docker.InspectResponse{SizeRw: &size}, nil)
	proxy.On("ContainerInspect", mock.Anything, "unmeasured").Return(docker.InspectResponse{}, nil)
	client := &Client{cli: proxy, host: container.Host{ID: "localhost"}, layerSizesCheap: true}

	got, err := client.ContainerSize(context.Background(), "measured")
	require.NoError(t, err)
	assert.Equal(t, int64(4096), got)

	_, err = client.ContainerSize(context.Background(), "unmeasured")
	assert.Error(t, err, "a missing size is not 0 bytes")
}

// btrfs and friends size a layer by diffing the whole filesystem, which ran a
// Synology daemon out of memory (#5371). They are refused without asking the daemon.
func Test_dockerClient_layerSizesRefusedOnFullWalkDrivers(t *testing.T) {
	proxy := new(mockedProxy)
	client := &Client{cli: proxy, host: container.Host{ID: "localhost"}}

	_, err := client.ContainerSizes(context.Background())
	assert.ErrorIs(t, err, container.ErrLayerSizeUnsupported)
	_, err = client.ContainerSize(context.Background(), "abc")
	assert.ErrorIs(t, err, container.ErrLayerSizeUnsupported)
	proxy.AssertNotCalled(t, "ContainerList", mock.Anything, mock.Anything)
	proxy.AssertNotCalled(t, "ContainerInspect", mock.Anything, mock.Anything)
}

func Test_layerSizesCheap(t *testing.T) {
	for _, tc := range []struct {
		driver string
		status [][2]string
		want   bool
	}{
		{"overlay2", [][2]string{{"Native Overlay Diff", "true"}}, true},
		{"overlay2", nil, true},
		{"overlay2", [][2]string{{"Native Overlay Diff", "false"}}, false},
		{"overlay", nil, true},
		{"overlayfs", [][2]string{{"driver-type", "io.containerd.snapshotter.v1"}}, true},
		{"btrfs", nil, false},
		{"zfs", nil, false},
		{"vfs", nil, false},
		{"fuse-overlayfs", nil, false},
		{"", nil, false},
	} {
		got := layerSizesCheap(system.Info{Driver: tc.driver, DriverStatus: tc.status})
		assert.Equal(t, tc.want, got, "%s %v", tc.driver, tc.status)
	}
}

func Test_dockerClient_ContainerActions_happy(t *testing.T) {
	proxy := new(mockedProxy)
	client := &Client{cli: proxy, host: container.Host{ID: "localhost"}, info: system.Info{}}

	state := &docker.State{Status: "running", StartedAt: time.Now().Format(time.RFC3339Nano)}
	json := docker.InspectResponse{ID: "abcdefghijkl", State: state, HostConfig: &docker.HostConfig{}, Config: &docker.Config{Tty: false}}

	proxy.On("ContainerInspect", mock.Anything, "abcdefghijkl").Return(json, nil)
	proxy.On("ContainerStart", mock.Anything, "abcdefghijkl", mock.Anything).Return(nil)
	proxy.On("ContainerStop", mock.Anything, "abcdefghijkl", mock.Anything).Return(nil)
	proxy.On("ContainerRestart", mock.Anything, "abcdefghijkl", mock.Anything).Return(nil)

	c, err := client.FindContainer(context.Background(), "abcdefghijkl")
	require.NoError(t, err, "error should not be thrown")

	assert.Equal(t, c.ID, "abcdefghijkl")

	actions := []string{"start", "stop", "restart"}
	for _, action := range actions {
		err := client.ContainerActions(context.Background(), container.ContainerAction(action), c.ID)
		require.NoError(t, err, "error should not be thrown")
		assert.Equal(t, err, nil)
	}

	proxy.AssertExpectations(t)
}

func Test_dockerClient_ContainerActions_error(t *testing.T) {

	proxy := new(mockedProxy)
	client := &Client{cli: proxy, host: container.Host{ID: "localhost"}, info: system.Info{}}
	proxy.On("ContainerInspect", mock.Anything, "random-id").Return(docker.InspectResponse{}, errors.New("not found"))
	proxy.On("ContainerStart", mock.Anything, mock.Anything, mock.Anything).Return(errors.New("test"))
	proxy.On("ContainerStop", mock.Anything, mock.Anything, mock.Anything).Return(errors.New("test"))
	proxy.On("ContainerRestart", mock.Anything, mock.Anything, mock.Anything).Return(errors.New("test"))

	c, err := client.FindContainer(context.Background(), "random-id")
	require.Error(t, err, "error should be thrown")

	actions := []string{"start", "stop", "restart"}
	for _, action := range actions {
		err := client.ContainerActions(context.Background(), container.ContainerAction(action), c.ID)
		require.Error(t, err, "error should be thrown")
		assert.Error(t, err, "error should have been returned")
	}

	proxy.AssertExpectations(t)
}

func Test_newContainer_labelPriority(t *testing.T) {
	tests := []struct {
		name          string
		labels        map[string]string
		containerName string
		expectedName  string
		expectedGroup string
	}{
		{
			name:          "dozzle labels take priority",
			labels:        map[string]string{"dev.dozzle.name": "dozzle-name", "coolify.serviceName": "coolify-name", "dev.dozzle.group": "dozzle-group", "coolify.projectName": "coolify-project"},
			containerName: "/docker-name",
			expectedName:  "dozzle-name",
			expectedGroup: "dozzle-group",
		},
		{
			name:          "coolify labels as fallback",
			labels:        map[string]string{"coolify.serviceName": "coolify-name", "coolify.projectName": "coolify-project"},
			containerName: "/docker-name",
			expectedName:  "coolify-name",
			expectedGroup: "coolify-project",
		},
		{
			name:          "docker name as final fallback",
			labels:        map[string]string{},
			containerName: "/docker-name",
			expectedName:  "docker-name",
			expectedGroup: "",
		},
		{
			name:          "coolify name with dozzle group",
			labels:        map[string]string{"coolify.serviceName": "coolify-name", "dev.dozzle.group": "dozzle-group"},
			containerName: "/docker-name",
			expectedName:  "coolify-name",
			expectedGroup: "dozzle-group",
		},
		{
			name:          "coolify preview includes PR id",
			labels:        map[string]string{"coolify.serviceName": "coolify-name", "coolify.pullRequestId": "1241", "coolify.projectName": "coolify-project"},
			containerName: "/docker-name",
			expectedName:  "PR 1241 · coolify-name",
			expectedGroup: "coolify-project",
		},
		{
			name:          "coolify pullRequestId 0 is not a preview",
			labels:        map[string]string{"coolify.serviceName": "coolify-name", "coolify.pullRequestId": "0", "coolify.projectName": "coolify-project"},
			containerName: "/docker-name",
			expectedName:  "coolify-name",
			expectedGroup: "coolify-project",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			summary := docker.Summary{
				ID:     "abcdefghijklmnopqrst",
				Names:  []string{tt.containerName},
				Labels: tt.labels,
			}
			c := newContainer(summary, "localhost")
			assert.Equal(t, tt.expectedName, c.Name)
			assert.Equal(t, tt.expectedGroup, c.Group)
		})
	}
}

func Test_newContainer_ports(t *testing.T) {
	summary := docker.Summary{
		ID:    "abcdefghijklmnopqrst",
		Names: []string{"/app"},
		Ports: []docker.PortSummary{
			{IP: netip.MustParseAddr("0.0.0.0"), PublicPort: 8080, PrivatePort: 80, Type: "tcp"},
			{IP: netip.MustParseAddr("::"), PublicPort: 8080, PrivatePort: 80, Type: "tcp"},
			{PrivatePort: 9000, Type: "tcp"},
		},
	}

	c := newContainer(summary, "localhost")
	assert.Equal(t, []string{"0.0.0.0:8080->80/tcp", ":::8080->80/tcp"}, c.Ports)
}

func Test_newContainerFromJSON_labelPriority(t *testing.T) {
	tests := []struct {
		name          string
		labels        map[string]string
		containerName string
		expectedName  string
		expectedGroup string
	}{
		{
			name:          "dozzle labels take priority",
			labels:        map[string]string{"dev.dozzle.name": "dozzle-name", "coolify.serviceName": "coolify-name", "dev.dozzle.group": "dozzle-group", "coolify.projectName": "coolify-project"},
			containerName: "/docker-name",
			expectedName:  "dozzle-name",
			expectedGroup: "dozzle-group",
		},
		{
			name:          "coolify labels as fallback",
			labels:        map[string]string{"coolify.serviceName": "coolify-name", "coolify.projectName": "coolify-project"},
			containerName: "/docker-name",
			expectedName:  "coolify-name",
			expectedGroup: "coolify-project",
		},
		{
			name:          "docker name as final fallback",
			labels:        map[string]string{},
			containerName: "/docker-name",
			expectedName:  "docker-name",
			expectedGroup: "",
		},
		{
			name:          "coolify preview includes PR id",
			labels:        map[string]string{"coolify.serviceName": "coolify-name", "coolify.pullRequestId": "1241", "coolify.projectName": "coolify-project"},
			containerName: "/docker-name",
			expectedName:  "PR 1241 · coolify-name",
			expectedGroup: "coolify-project",
		},
		{
			name:          "coolify pullRequestId 0 is not a preview",
			labels:        map[string]string{"coolify.serviceName": "coolify-name", "coolify.pullRequestId": "0", "coolify.projectName": "coolify-project"},
			containerName: "/docker-name",
			expectedName:  "coolify-name",
			expectedGroup: "coolify-project",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state := &docker.State{Status: "running", StartedAt: time.Now().Format(time.RFC3339Nano)}
			json := docker.InspectResponse{
				ID:         "abcdefghijklmnopqrst",
				Name:       tt.containerName,
				State:      state,
				HostConfig: &docker.HostConfig{},
				Config:     &docker.Config{Labels: tt.labels},
			}
			c := newContainerFromJSON(json, "localhost")
			assert.Equal(t, tt.expectedName, c.Name)
			assert.Equal(t, tt.expectedGroup, c.Group)
		})
	}
}

func Test_newContainerFromJSON_healthOnlyWhileRunning(t *testing.T) {
	inspect := func(state *docker.State) docker.InspectResponse {
		return docker.InspectResponse{
			ID:         "abcdefghijklmnopqrst",
			Name:       "/health",
			State:      state,
			HostConfig: &docker.HostConfig{},
			Config:     &docker.Config{},
		}
	}

	running := newContainerFromJSON(inspect(&docker.State{
		Status:  "running",
		Running: true,
		Health:  &docker.Health{Status: "healthy"},
	}), "localhost")
	assert.Equal(t, "healthy", running.Health)

	// Docker reports the last check of a stopped container, flipped to unhealthy by the kill.
	exited := newContainerFromJSON(inspect(&docker.State{
		Status: "exited",
		Health: &docker.Health{Status: "unhealthy"},
	}), "localhost")
	assert.Empty(t, exited.Health)
}

// A binding with no HostIp is the zero netip.Addr, which must not print as "invalid IP".
func Test_newContainerFromJSON_portWithoutHostIP(t *testing.T) {
	c := newContainerFromJSON(docker.InspectResponse{
		ID:    "abcdefghijklmnopqrst",
		Name:  "/ports",
		State: &docker.State{Status: "running", Running: true},
		HostConfig: &docker.HostConfig{PortBindings: network.PortMap{
			network.MustParsePort("5432/tcp"): {{HostPort: "5432"}},
		}},
		Config: &docker.Config{},
	}, "localhost")

	assert.Equal(t, []string{":5432->5432/tcp"}, c.Ports)
}

// The host port Docker picked is only in NetworkSettings: HostConfig has "" for "80", the
// whole range for "18200-18210:81", and nothing for a port published by --publish-all.
func Test_newContainerFromJSON_boundPorts(t *testing.T) {
	inspect := docker.InspectResponse{
		ID:    "abcdefghijklmnopqrst",
		Name:  "/ports",
		State: &docker.State{Status: "running", Running: true},
		HostConfig: &docker.HostConfig{PublishAllPorts: true, PortBindings: network.PortMap{
			network.MustParsePort("80/tcp"): {{}},
			network.MustParsePort("81/tcp"): {{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: "18200-18210"}},
		}},
		Config: &docker.Config{},
		NetworkSettings: &docker.NetworkSettings{Ports: network.PortMap{
			network.MustParsePort("80/tcp"): {
				{HostIP: netip.MustParseAddr("0.0.0.0"), HostPort: "32769"},
				{HostIP: netip.MustParseAddr("::"), HostPort: "32769"},
			},
			network.MustParsePort("81/tcp"): {{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: "18200"}},
			network.MustParsePort("82/tcp"): {{HostIP: netip.MustParseAddr("0.0.0.0"), HostPort: "32770"}},
			network.MustParsePort("83/tcp"): nil,
		}},
	}
	assert.ElementsMatch(t, []string{
		"0.0.0.0:32769->80/tcp",
		":::32769->80/tcp",
		"127.0.0.1:18200->81/tcp",
		"0.0.0.0:32770->82/tcp",
	}, newContainerFromJSON(inspect, "localhost").Ports)

	// Docker empties NetworkSettings.Ports when the container stops.
	inspect.State = &docker.State{Status: "exited"}
	inspect.NetworkSettings.Ports = network.PortMap{}
	inspect.HostConfig.PortBindings = network.PortMap{network.MustParsePort("80/tcp"): {{HostPort: "8080"}}}
	assert.Equal(t, []string{":8080->80/tcp"}, newContainerFromJSON(inspect, "localhost").Ports)
}

func Test_newContainerFromJSON_cpuLimit(t *testing.T) {
	tests := []struct {
		name      string
		resources docker.Resources
		want      float64
	}{
		{"no limit", docker.Resources{}, 0},
		{"--cpus", docker.Resources{NanoCPUs: 1_500_000_000}, 1.5},
		{"--cpu-quota with the default period", docker.Resources{CPUQuota: 50_000}, 0.5},
		{"--cpu-quota with --cpu-period", docker.Resources{CPUQuota: 100_000, CPUPeriod: 50_000}, 2},
		{"--cpu-period alone", docker.Resources{CPUPeriod: 50_000}, 0},
		{"unlimited quota", docker.Resources{CPUQuota: -1}, 0},
		{"--cpus on Podman, which reports both", docker.Resources{NanoCPUs: 500_000_000, CPUQuota: 50_000, CPUPeriod: 100_000}, 0.5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newContainerFromJSON(docker.InspectResponse{
				ID:         "abcdefghijklmnopqrst",
				State:      &docker.State{Status: "running", Running: true},
				HostConfig: &docker.HostConfig{Resources: tt.resources},
				Config:     &docker.Config{},
			}, "localhost")
			assert.Equal(t, tt.want, c.CPULimit)
		})
	}
}

func Test_dockerClient_ContainerCreate_multiNetwork(t *testing.T) {
	proxy := new(mockedProxy)
	proxy.On("ImageInspect", mock.Anything, "old-img").Return(client.ImageInspectResult{}, errors.New("missing"))
	proxy.On("ContainerCreate", mock.Anything, mock.MatchedBy(func(opts client.ContainerCreateOptions) bool {
		return opts.Name == "web" &&
			opts.NetworkingConfig != nil &&
			len(opts.NetworkingConfig.EndpointsConfig) == 1 &&
			opts.NetworkingConfig.EndpointsConfig["net1"] != nil
	})).Return(client.ContainerCreateResult{ID: "new-id"}, nil)
	proxy.On("NetworkConnect", mock.Anything, "net2", client.NetworkConnectOptions{
		Container:      "new-id",
		EndpointConfig: &network.EndpointSettings{Aliases: []string{"web"}},
	}).Return(nil)

	c := &Client{cli: proxy, host: container.Host{ID: "localhost"}}
	id, err := c.ContainerCreate(context.Background(), docker.InspectResponse{
		ID:         "1111111111110000000000000000000000000000000000000000000000000000",
		Image:      "old-img",
		Config:     &docker.Config{Image: "nginx:latest"},
		HostConfig: &docker.HostConfig{NetworkMode: "net1"},
		NetworkSettings: &docker.NetworkSettings{
			Networks: map[string]*network.EndpointSettings{
				"net1": {Aliases: []string{"web"}},
				"net2": {Aliases: []string{"web"}},
			},
		},
	}, "web")

	require.NoError(t, err)
	assert.Equal(t, "new-id", id)
	proxy.AssertExpectations(t)
}

func Test_dockerClient_ContainerCreate_networkConnectFailure(t *testing.T) {
	proxy := new(mockedProxy)
	proxy.On("ImageInspect", mock.Anything, "old-img").Return(client.ImageInspectResult{}, errors.New("missing"))
	proxy.On("ContainerCreate", mock.Anything, mock.Anything).Return(client.ContainerCreateResult{ID: "new-id"}, nil)
	proxy.On("NetworkConnect", mock.Anything, "net2", mock.Anything).Return(errors.New("network gone"))
	proxy.On("ContainerRemove", mock.Anything, "new-id", client.ContainerRemoveOptions{Force: true}).Return(nil)

	c := &Client{cli: proxy, host: container.Host{ID: "localhost"}}
	id, err := c.ContainerCreate(context.Background(), docker.InspectResponse{
		ID:         "1111111111110000000000000000000000000000000000000000000000000000",
		Image:      "old-img",
		Config:     &docker.Config{Image: "nginx:latest"},
		HostConfig: &docker.HostConfig{NetworkMode: "net1"},
		NetworkSettings: &docker.NetworkSettings{
			Networks: map[string]*network.EndpointSettings{
				"net1": {Aliases: []string{"web"}},
				"net2": {Aliases: []string{"web"}},
			},
		},
	}, "web")

	require.ErrorContains(t, err, "connect network net2")
	assert.Empty(t, id)
	proxy.AssertExpectations(t)
}

func Test_newContainer_exitCodeFromStatus(t *testing.T) {
	for status, want := range map[string]int{
		"Exited (2) 3 hours ago":         2,
		"Exited (0) 1 second ago":        0,
		"Restarting (137) 4 seconds ago": 137,
		"Up 3 hours (healthy)":           0,
		"Created":                        0,
	} {
		assert.Equal(t, want, newContainer(docker.Summary{ID: "abcdefghijklmnop", Status: status}, "h").ExitCode, status)
	}
}
