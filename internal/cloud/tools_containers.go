package cloud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/imagecheck"
	pb "github.com/amir20/dozzle/proto/cloud"
	"github.com/rs/zerolog/log"
)

type inspectContainerArgs struct {
	ContainerID string `json:"container_id"`
	Host        string `json:"host_id"`
}

type findContainersArgs struct {
	Name   string `json:"name"`
	Image  string `json:"image"`
	State  string `json:"state"`
	Health string `json:"health"`
}

func executeListHosts(deps ToolDeps) (*pb.CallToolResponse, error) {
	hosts := deps.scoped().Hosts()
	result := make([]*pb.HostInfo, len(hosts))
	for i, h := range hosts {
		result[i] = &pb.HostInfo{
			Id:            h.ID,
			Name:          h.Name,
			NCpu:          int32(h.NCPU),
			MemTotal:      h.MemTotal,
			DockerVersion: h.DockerVersion,
			AgentVersion:  h.AgentVersion,
			Type:          h.Type,
			Available:     h.Available,
		}
		// A host that is down still carries the last numbers read from it.
		if h.Available {
			result[i].DiskTotal, result[i].DiskFree = h.DiskTotal, h.DiskFree
		}
	}
	return &pb.CallToolResponse{
		Success: true,
		Result:  &pb.CallToolResponse_ListHosts{ListHosts: &pb.ListHostsResult{Hosts: result}},
	}, nil
}

func executeFindContainers(argsJSON string, deps ToolDeps) (*pb.CallToolResponse, error) {
	var args findContainersArgs
	if argsJSON != "" {
		if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
			return nil, fmt.Errorf("failed to parse arguments: %w", err)
		}
	}

	containers, errs := deps.scoped().ListAllContainers()
	logHostErrors(errs)
	hostNames := buildHostNameMap(deps.HostService)

	result := make([]*pb.ContainerInfo, 0, len(containers))
	for _, c := range containers {
		if args.Name != "" && !containsIgnoreCase(c.Name, args.Name) {
			continue
		}
		if args.Image != "" && !containsIgnoreCase(c.Image, args.Image) {
			continue
		}
		if args.State != "" && !strings.EqualFold(c.State, args.State) {
			continue
		}
		if args.Health != "" && !strings.EqualFold(c.Health, args.Health) {
			continue
		}
		result = append(result, containerToProto(c, hostNames))
	}
	return &pb.CallToolResponse{
		Success: true,
		Result:  &pb.CallToolResponse_ListContainers{ListContainers: &pb.ListContainersResult{Containers: result}},
	}, nil
}

func executeListRunningContainers(deps ToolDeps) (*pb.CallToolResponse, error) {
	containers, errs := deps.scoped().ListAllContainers()
	logHostErrors(errs)
	hostNames := buildHostNameMap(deps.HostService)

	result := make([]*pb.ContainerInfo, 0, len(containers))
	for _, c := range containers {
		if c.State != "running" {
			continue
		}
		result = append(result, containerToProto(c, hostNames))
	}
	return &pb.CallToolResponse{
		Success: true,
		Result:  &pb.CallToolResponse_ListContainers{ListContainers: &pb.ListContainersResult{Containers: result}},
	}, nil
}

func executeListAllContainers(deps ToolDeps) (*pb.CallToolResponse, error) {
	containers, errs := deps.scoped().ListAllContainers()
	logHostErrors(errs)
	hostNames := buildHostNameMap(deps.HostService)

	result := make([]*pb.ContainerInfo, 0, len(containers))
	for _, c := range containers {
		result = append(result, containerToProto(c, hostNames))
	}
	return &pb.CallToolResponse{
		Success: true,
		Result:  &pb.CallToolResponse_ListContainers{ListContainers: &pb.ListContainersResult{Containers: result}},
	}, nil
}

const (
	statsPoll    = time.Second // how often a host sends a sample
	firstSamples = 2           // the network totals over 5 minutes need two
)

// containersWithStats lists the containers with their stats history. Every call holds
// the stats of each host for a moment, so they keep streaming for the next one. Hosts
// that had no history yet are waited for, up to container.StatsHold.
func containersWithStats(ctx context.Context, deps ToolDeps) []container.Container {
	hosts := deps.scoped()
	containers, errs := hosts.ListAllContainers()
	logHostErrors(errs)

	running := map[string]string{} // host -> one of its running containers
	warm := map[string]bool{}
	for _, c := range containers {
		if c.State != "running" {
			continue
		}
		running[c.Host] = c.ID
		if c.Stats != nil && c.Stats.Len() >= firstSamples {
			warm[c.Host] = true
		}
	}

	cold := map[string]bool{}
	for host, id := range running {
		svc, err := hosts.FindContainer(host, id)
		if err != nil {
			log.Debug().Err(err).Str("host", host).Msg("could not start stats")
			continue
		}
		svc.HoldStats(ctx)
		cold[host] = !warm[host]
	}

	waiting := func(c container.Container) bool {
		return c.State == "running" && cold[c.Host] && (c.Stats == nil || c.Stats.Len() < firstSamples)
	}
	ticker := time.NewTicker(statsPoll)
	defer ticker.Stop()
	start := time.Now()
	deadline := time.After(container.StatsHold)
	for slices.ContainsFunc(containers, waiting) {
		select {
		case <-ticker.C:
			// Read before the list, which can hang on a dead host: the others' answers
			// are as old as its start.
			late := time.Since(start) >= container.FirstStatWait
			// A host that fails to list this time keeps its last entries.
			latest, _ := hosts.ListAllContainers()
			containers = slices.DeleteFunc(containers, func(c container.Container) bool {
				return slices.ContainsFunc(latest, func(l container.Container) bool { return l.Host == c.Host })
			})
			containers = append(containers, latest...)
			if late {
				sending := map[string]bool{}
				for _, c := range containers {
					if c.Stats != nil && c.Stats.Len() > 0 {
						sending[c.Host] = true
					}
				}
				for host := range cold {
					cold[host] = cold[host] && sending[host]
				}
			}
		case <-deadline:
			return containers
		case <-ctx.Done():
			return containers
		}
	}
	return containers
}

func executeGetRunningContainerStats(ctx context.Context, deps ToolDeps) (*pb.CallToolResponse, error) {
	containers := containersWithStats(ctx, deps)
	hostNames := buildHostNameMap(deps.HostService)

	result := make([]*pb.ContainerStatEntry, 0, len(containers))
	for _, c := range containers {
		if c.State != "running" {
			continue
		}
		if c.Stats == nil || c.Stats.Len() == 0 {
			continue
		}

		stats := c.Stats.Data()
		latest := stats[len(stats)-1]
		first := stats[0]

		var maxCPU, maxMem float64
		for _, s := range stats {
			maxCPU = max(maxCPU, s.CPUPercent)
			maxMem = max(maxMem, s.MemoryPercent)
		}

		var rxDelta, txDelta uint64
		if latest.NetworkRxTotal >= first.NetworkRxTotal {
			rxDelta = latest.NetworkRxTotal - first.NetworkRxTotal
		}
		if latest.NetworkTxTotal >= first.NetworkTxTotal {
			txDelta = latest.NetworkTxTotal - first.NetworkTxTotal
		}

		result = append(result, &pb.ContainerStatEntry{
			Id:             c.ID,
			Name:           c.Name,
			Host:           resolveHostName(c.Host, hostNames),
			HostId:         c.Host,
			CpuPercent:     latest.CPUPercent,
			MemoryPercent:  latest.MemoryPercent,
			MemoryUsage:    latest.MemoryUsage,
			MaxCpu_5Min:    maxCPU,
			MaxMemory_5Min: maxMem,
			NetworkRxTotal: latest.NetworkRxTotal,
			NetworkTxTotal: latest.NetworkTxTotal,
			NetworkRx_5Min: rxDelta,
			NetworkTx_5Min: txDelta,
		})
	}
	return &pb.CallToolResponse{
		Success: true,
		Result:  &pb.CallToolResponse_ContainerStats{ContainerStats: &pb.ContainerStatsResult{Stats: result}},
	}, nil
}

func executeInspectContainer(ctx context.Context, argsJSON string, deps ToolDeps) (*pb.CallToolResponse, error) {
	var args inspectContainerArgs
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
		return nil, fmt.Errorf("failed to parse arguments: %w", err)
	}
	// Read-only: resolve an ambiguous name in one shot rather than erroring and
	// forcing a find_containers round-trip. The note is discarded here because
	// inspect already returns the concrete id/name/state, which is itself the
	// disambiguation — no need to mangle those structured fields with prose.
	hostID, containerID, _, err := resolveContainerRefRead(args.ContainerID, args.Host, deps)
	if err != nil {
		return nil, err
	}

	cs, err := deps.scoped().FindContainer(hostID, containerID)
	if err != nil {
		return nil, fmt.Errorf("container not found: %w", err)
	}

	result := inspectResult(cs.Container, buildHostNameMap(deps.HostService))
	result.HealthLog = recentHealthProbes(ctx, cs)
	return &pb.CallToolResponse{
		Success: true,
		Result:  &pb.CallToolResponse_InspectContainer{InspectContainer: result},
	}, nil
}

const (
	// healthLogProbes is how many of Docker's last five healthcheck runs
	// inspect_container returns, newest kept.
	healthLogProbes = 3
	// healthLogOutputBytes clips each run's output. Docker keeps up to 4 KiB.
	healthLogOutputBytes = 500
	// healthLogTimeout bounds the live read so a slow engine or agent cannot
	// hold up the rest of the inspect.
	healthLogTimeout = 5 * time.Second
)

// healthLogSource is the part of a ContainerService recentHealthProbes reads.
type healthLogSource interface {
	HealthLog(ctx context.Context) ([]container.HealthProbe, error)
}

// recentHealthProbes reads the last healthcheck runs live from the engine.
// The store caches only the status, so this is the one place their exit codes
// and output show up. A failed read leaves them out rather than failing the
// inspect.
func recentHealthProbes(ctx context.Context, src healthLogSource) []*pb.HealthProbe {
	ctx, cancel := context.WithTimeout(ctx, healthLogTimeout)
	defer cancel()
	probes, err := src.HealthLog(ctx)
	if err != nil {
		if !errors.Is(err, errors.ErrUnsupported) {
			log.Debug().Err(err).Msg("inspect_container: could not read healthcheck runs")
		}
		return nil
	}
	if len(probes) > healthLogProbes {
		probes = probes[len(probes)-healthLogProbes:]
	}
	out := make([]*pb.HealthProbe, 0, len(probes))
	for _, p := range probes {
		out = append(out, &pb.HealthProbe{
			Start:    formatTimeOrEmpty(p.Start),
			End:      formatTimeOrEmpty(p.End),
			ExitCode: int32(p.ExitCode),
			Output:   clipUTF8(strings.TrimSpace(p.Output), healthLogOutputBytes),
		})
	}
	return out
}

// inspectResult is what inspect_container and inspect_containers return for
// one container.
func inspectResult(c container.Container, hostNames map[string]string) *pb.InspectContainerResult {
	return &pb.InspectContainerResult{
		Id:            c.ID,
		Name:          c.Name,
		Image:         c.Image,
		Command:       c.Command,
		Created:       c.Created.UTC().Format(time.RFC3339),
		StartedAt:     c.StartedAt.UTC().Format(time.RFC3339),
		FinishedAt:    formatTimeOrEmpty(c.FinishedAt),
		State:         c.State,
		Health:        c.Health,
		HostName:      resolveHostName(c.Host, hostNames),
		HostId:        c.Host,
		Labels:        c.Labels,
		MemoryLimit:   c.MemoryLimit,
		CpuLimit:      c.CPULimit,
		Ports:         c.Ports,
		Mounts:        mountStrings(c.Mounts),
		MountDetails:  mountDetails(c.Mounts),
		RestartPolicy: c.RestartPolicy,
		NetworkMode:   c.NetworkMode,
		RestartCount:  int32(c.RestartCount),
		OomKilled:     c.OOMKilled,
		ExitCode:      int32(c.ExitCode),
	}
}

var errImageChecksOff = errors.New("image update checks are off on this Dozzle instance (--image-check-mode)")

type checkImageUpdatesArgs struct {
	Name    string `json:"name"`
	Image   string `json:"image"`
	Refresh bool   `json:"refresh"`
}

// executeCheckImageUpdates answers with every checked container, current ones
// included, so the cloud can say how many are up to date and why some could
// not be checked rather than only listing what is outdated.
func executeCheckImageUpdates(ctx context.Context, argsJSON string, deps ToolDeps) (*pb.CallToolResponse, error) {
	if !deps.ImageCheckMode.Allows(true) {
		return nil, errImageChecksOff
	}

	var args checkImageUpdatesArgs
	if argsJSON != "" {
		if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
			return nil, fmt.Errorf("failed to parse arguments: %w", err)
		}
	}

	containers, errs := deps.scoped().ListAllContainers()
	logHostErrors(errs)
	var matched []container.Container
	for _, c := range containers {
		if (args.Name == "" || containsIgnoreCase(c.Name, args.Name)) &&
			(args.Image == "" || containsIgnoreCase(c.Image, args.Image)) {
			matched = append(matched, c)
		}
	}
	// The listing is scoped, so each lookup after it can skip the labels
	// rather than re-list a host per container.
	updates := container.CheckImageUpdates(ctx, deps.HostService, matched, args.Refresh)
	hostNames := buildHostNameMap(deps.HostService)

	result := make([]*pb.ContainerInfo, len(updates))
	for i, u := range updates {
		info := containerToProto(u.Container, hostNames)
		info.ImageUpdate = &pb.ImageUpdate{
			Status:       string(u.Result.Status),
			LocalDigest:  u.Result.LocalDigest,
			RemoteDigest: u.Result.RemoteDigest,
			Reason:       u.Result.Reason,
			CheckedAt:    u.Result.CheckedAt.Unix(),
		}
		result[i] = info
	}
	return &pb.CallToolResponse{
		Success: true,
		Result:  &pb.CallToolResponse_ListContainers{ListContainers: &pb.ListContainersResult{Containers: result}},
	}, nil
}

// executeListImageTags asks the registry from here even for a container on an
// agent, as the web's listImageTags does.
func executeListImageTags(ctx context.Context, argsJSON string, deps ToolDeps) (*pb.CallToolResponse, error) {
	if !deps.ImageCheckMode.Allows(true) {
		return nil, errImageChecksOff
	}
	var args containerActionArgs
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
		return nil, fmt.Errorf("failed to parse arguments: %w", err)
	}
	hostID, containerID, err := resolveContainerRef(args.ContainerID, args.Host, deps)
	if err != nil {
		return nil, err
	}
	cs, err := deps.scoped().FindContainer(hostID, containerID)
	if err != nil {
		return nil, fmt.Errorf("container not found: %w", err)
	}
	image := cs.Container.FollowedImage()
	found, err := imagecheck.Shared().Tags(ctx, image, cs.Container.Labels)
	if err != nil {
		return nil, fmt.Errorf("could not list the tags of %s: %w", image, err)
	}
	return &pb.CallToolResponse{
		Success: true,
		Result: &pb.CallToolResponse_ListImageTags{ListImageTags: &pb.ListImageTagsResult{
			Image: image, Tags: found.Tags, Complete: found.Complete,
		}},
	}, nil
}
