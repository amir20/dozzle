package agent

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"strings"

	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/container/agent/pb"
	"github.com/amir20/dozzle/internal/imagecheck"
	"github.com/amir20/dozzle/internal/notification"
	"github.com/amir20/dozzle/internal/notification/dispatcher"
	"github.com/amir20/dozzle/types"
	"github.com/rs/zerolog/log"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"google.golang.org/grpc/status"
)

// NotificationConfigHandler handles notification config updates received from the main server
type NotificationConfigHandler interface {
	HandleNotificationConfig(subscriptions []types.SubscriptionConfig, dispatchers []types.DispatcherConfig) error
	SetCloudDispatcher(d dispatcher.Dispatcher)
	// SetCloudStreamLogs applies the hub's log-streaming choice. nil means the
	// hub did not say (an older build), which keeps the historical default.
	SetCloudStreamLogs(enabled *bool)
	ClearCloudDispatcher()
	GetNotificationStats() []types.SubscriptionStats
	// ApplyConfig runs apply unless what this process holds should stay. version
	// is as in the request, and empty says the sender has nothing configured.
	ApplyConfig(kind notification.ConfigKind, version *int64, empty bool, apply func() error) error
}

// ClientService is the interface for container operations used by the agent server
type ClientService interface {
	FindContainer(ctx context.Context, id string, labels container.ContainerLabels) (container.Container, error)
	ListContainers(ctx context.Context, filter container.ContainerLabels) ([]container.Container, error)
	Host(ctx context.Context) (container.Host, error)
	ContainerAction(ctx context.Context, container container.Container, action container.ContainerAction) error
	UpdateContainer(ctx context.Context, container container.Container, tag string, progressCh chan<- container.UpdateProgress) (bool, error)
	RollbackContainer(ctx context.Context, container container.Container, opts container.RollbackOptions, progressCh chan<- container.UpdateProgress) error
	CheckImageUpdate(ctx context.Context, container container.Container, force bool) (imagecheck.Result, error)
	LogsBetweenDates(ctx context.Context, container container.Container, from time.Time, to time.Time, stdTypes container.StdType) (<-chan *container.LogEvent, error)
	RawLogs(ctx context.Context, container container.Container, from time.Time, to time.Time, stdTypes container.StdType) (io.ReadCloser, error)
	LogHistogram(ctx context.Context, container container.Container, from time.Time, to time.Time, width time.Duration) (container.LogHistogram, error)
	SubscribeStats(context.Context, chan<- container.ContainerStat)
	SubscribeEvents(context.Context, chan<- container.ContainerEvent)
	SubscribeContainersStarted(context.Context, chan<- container.Container)
	StreamLogs(context.Context, container.Container, time.Time, container.StdType, chan<- *container.LogEvent) error
	Attach(context.Context, container.Container, container.ExecEventReader, io.Writer) error
	Exec(context.Context, container.Container, []string, container.ExecEventReader, io.Writer) error
}

// Restrictions are what an agent refuses whatever the hub asks, set with
// DOZZLE_ENABLE_ACTIONS=false and DOZZLE_ENABLE_SHELL=false on `dozzle agent`.
// They are reported to the hub in HostInfo so it can hide the controls instead
// of failing on them.
type Restrictions struct {
	DisableActions bool
	DisableShell   bool
}

var (
	errActionsDisabled = status.Error(codes.PermissionDenied, "actions are disabled on this agent")
	errShellDisabled   = status.Error(codes.PermissionDenied, "shell is disabled on this agent")
)

type server struct {
	service                   ClientService
	version                   string
	notificationConfigHandler NotificationConfigHandler
	restrictions              Restrictions

	pb.UnimplementedAgentServiceServer
}

func newServer(service ClientService, dozzleVersion string, notificationHandler NotificationConfigHandler, restrictions Restrictions) pb.AgentServiceServer {
	if notificationHandler == nil {
		log.Fatal().Msg("No notification config handler registered")
	}

	return &server{
		service:                   service,
		version:                   dozzleVersion,
		notificationConfigHandler: notificationHandler,
		restrictions:              restrictions,
	}
}

func (s *server) containerProto(c container.Container) *pb.Container {
	proto := containerToProto(c)
	if s.restrictions.DisableShell && len(proto.Env) > 0 {
		stripped := make([]string, len(proto.Env))
		for i, kv := range proto.Env {
			key, _, _ := strings.Cut(kv, "=")
			stripped[i] = key
		}
		proto.Env = stripped
	}
	return &proto
}

func (s *server) StreamLogs(in *pb.StreamLogsRequest, out pb.AgentService_StreamLogsServer) error {
	since := time.Time{}
	if in.Since != nil {
		since = in.Since.AsTime()
	}

	c, err := s.service.FindContainer(out.Context(), in.ContainerId, container.ContainerLabels{})
	if err != nil {
		return err
	}

	events := make(chan *container.LogEvent)
	var streamErr error
	go func() {
		defer close(events)
		streamErr = s.service.StreamLogs(out.Context(), c, since, container.StdType(in.StreamTypes), events)
	}()

	for event := range events {
		if event != nil {
			out.Send(&pb.StreamLogsResponse{
				Event: logEventToPb(event),
			})
		}
	}

	// Ending without the error would tell the hub that the container stopped.
	return streamErr
}

func (s *server) LogHistogram(ctx context.Context, in *pb.LogHistogramRequest) (*pb.LogHistogramResponse, error) {
	c, err := s.service.FindContainer(ctx, in.ContainerId, container.ContainerLabels{})
	if err != nil {
		return nil, err
	}

	h, err := s.service.LogHistogram(ctx, c, in.From.AsTime(), in.To.AsTime(), time.Duration(in.WidthSeconds)*time.Second)
	if err != nil {
		return nil, err
	}

	resp := &pb.LogHistogramResponse{Total: h.Total, Errors: h.Errors}
	if !h.ScannedFrom.IsZero() {
		resp.ScannedFrom = timestamppb.New(h.ScannedFrom)
	}
	if !h.Before.IsZero() {
		resp.Before = timestamppb.New(h.Before)
	}
	if !h.After.IsZero() {
		resp.After = timestamppb.New(h.After)
	}
	return resp, nil
}

func (s *server) LogsBetweenDates(in *pb.LogsBetweenDatesRequest, out pb.AgentService_LogsBetweenDatesServer) error {
	c, err := s.service.FindContainer(out.Context(), in.ContainerId, container.ContainerLabels{})
	if err != nil {
		return err
	}

	events, err := s.service.LogsBetweenDates(out.Context(), c, in.Since.AsTime(), in.Until.AsTime(), container.StdType(in.StreamTypes))
	if err != nil {
		return err
	}

	for {
		select {
		case event, ok := <-events:
			if !ok {
				// Channel closed, exit cleanly
				return nil
			}
			out.Send(&pb.StreamLogsResponse{
				Event: logEventToPb(event),
			})
		case <-out.Context().Done():
			return nil
		}
	}
}

func (s *server) StreamRawBytes(in *pb.StreamRawBytesRequest, out pb.AgentService_StreamRawBytesServer) error {
	c, err := s.service.FindContainer(out.Context(), in.ContainerId, container.ContainerLabels{})
	if err != nil {
		return err
	}

	reader, err := s.service.RawLogs(out.Context(), c, in.Since.AsTime(), in.Until.AsTime(), container.StdType(in.StreamTypes))
	if err != nil {
		return err
	}
	defer reader.Close()

	buf := make([]byte, 1024)
	for {
		n, err := reader.Read(buf)
		// A Read may return data and an error together; send the data first.
		if n > 0 {
			if sendErr := out.Send(&pb.StreamRawBytesResponse{
				Data: buf[:n],
			}); sendErr != nil {
				return sendErr
			}
		}

		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}

		if n == 0 {
			break
		}
	}

	return nil
}

func (s *server) StreamEvents(in *pb.StreamEventsRequest, out pb.AgentService_StreamEventsServer) error {
	// buffered: Send blocks on gRPC flow control, and an unbuffered channel makes the
	// store drop an event for any blip at all rather than only for a real stall
	events := make(chan container.ContainerEvent, 64)

	ctx := container.WithSubscriberName(out.Context(), "agent-stream")
	if in.GetWithoutStats() {
		ctx = container.WithoutStats(ctx)
	}
	s.service.SubscribeEvents(ctx, events)

	for {
		select {
		case event := <-events:
			pbEvent := &pb.ContainerEvent{
				ActorId:         event.ActorID,
				Name:            event.Name,
				Host:            event.Host,
				Timestamp:       timestamppb.New(event.Time),
				ActorAttributes: event.ActorAttributes,
			}
			if event.Container != nil {
				pbEvent.Container = s.containerProto(*event.Container)
			}
			out.Send(&pb.StreamEventsResponse{Event: pbEvent})
		case <-out.Context().Done():
			return nil
		}
	}
}

func (s *server) StreamStats(in *pb.StreamStatsRequest, out pb.AgentService_StreamStatsServer) error {
	// buffered for the same reason as StreamEvents: the collector drops a stat for a
	// subscriber that does not read in time
	stats := make(chan container.ContainerStat, 64)

	s.service.SubscribeStats(out.Context(), stats)

	for {
		select {
		case stat := <-stats:
			out.Send(&pb.StreamStatsResponse{
				Stat: &pb.ContainerStat{
					Id:             stat.ID,
					CpuPercent:     stat.CPUPercent,
					MemoryPercent:  stat.MemoryPercent,
					MemoryUsage:    stat.MemoryUsage,
					NetworkRxTotal: stat.NetworkRxTotal,
					NetworkTxTotal: stat.NetworkTxTotal,
					DiskReadTotal:  stat.DiskReadTotal,
					DiskWriteTotal: stat.DiskWriteTotal,
				},
			})
		case <-out.Context().Done():
			return nil
		}
	}
}

func (s *server) FindContainer(ctx context.Context, in *pb.FindContainerRequest) (*pb.FindContainerResponse, error) {
	labels := make(container.ContainerLabels)
	if in.GetFilter() != nil {
		for k, v := range in.GetFilter() {
			labels[k] = append(labels[k], v.GetValues()...)
		}
	}

	c, err := s.service.FindContainer(ctx, in.ContainerId, labels)
	if err != nil {
		return nil, status.Error(codes.NotFound, err.Error())
	}
	return &pb.FindContainerResponse{
		Container: s.containerProto(c),
	}, nil
}

func (s *server) ListContainers(ctx context.Context, in *pb.ListContainersRequest) (*pb.ListContainersResponse, error) {
	labels := make(container.ContainerLabels)
	if in.GetFilter() != nil {
		for k, v := range in.GetFilter() {
			labels[k] = append(labels[k], v.GetValues()...)
		}
	}

	containers, err := s.service.ListContainers(ctx, labels)
	if err != nil {
		return nil, err
	}

	var pbContainers []*pb.Container
	for _, c := range containers {
		pbContainers = append(pbContainers, s.containerProto(c))
	}

	return &pb.ListContainersResponse{
		Containers: pbContainers,
	}, nil
}

func (s *server) HostInfo(ctx context.Context, in *pb.HostInfoRequest) (*pb.HostInfoResponse, error) {
	host, err := s.service.Host(ctx)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	out := &pb.Host{
		Id:              host.ID,
		Name:            host.Name,
		CpuCores:        uint32(host.NCPU),
		Memory:          uint64(host.MemTotal),
		DockerVersion:   host.DockerVersion,
		Runtime:         host.Runtime,
		AgentVersion:    s.version,
		ConfigVersions:  true,
		ActionsDisabled: s.restrictions.DisableActions,
		ShellDisabled:   s.restrictions.DisableShell,
	}
	setHostMetricsProto(out, host)
	return &pb.HostInfoResponse{Host: out}, nil
}

func (s *server) StreamContainerStarted(in *pb.StreamContainerStartedRequest, out pb.AgentService_StreamContainerStartedServer) error {
	containers := make(chan container.Container)

	go s.service.SubscribeContainersStarted(out.Context(), containers)

	for {
		select {
		case container := <-containers:
			out.Send(&pb.StreamContainerStartedResponse{
				Container: s.containerProto(container),
			})
		case <-out.Context().Done():
			return nil
		}
	}
}

func (s *server) PruneHost(ctx context.Context, in *pb.PruneHostRequest) (_ *pb.PruneHostResponse, err error) {
	defer func() { audit(ctx, "prune", "", err) }()
	if s.restrictions.DisableActions {
		return nil, errActionsDisabled
	}
	pruner, ok := s.service.(container.HostPruner)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "this host cannot prune")
	}
	result, err := pruner.PruneHost(ctx, container.PruneOptions{
		Images:     in.Images,
		Volumes:    in.Volumes,
		Containers: in.Containers,
		BuildCache: in.BuildCache,
	})
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &pb.PruneHostResponse{SpaceReclaimed: result.SpaceReclaimed}, nil
}

func (s *server) HealthLog(ctx context.Context, req *pb.HealthLogRequest) (*pb.HealthLogResponse, error) {
	reader, ok := s.service.(container.HealthLogReader)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "this host cannot read healthcheck runs")
	}
	c, err := s.service.FindContainer(ctx, req.ContainerId, container.ContainerLabels{})
	if err != nil {
		return nil, status.Error(codes.NotFound, err.Error())
	}
	probes, err := reader.HealthLog(ctx, c)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	resp := &pb.HealthLogResponse{Probes: make([]*pb.HealthProbe, 0, len(probes))}
	for _, p := range probes {
		resp.Probes = append(resp.Probes, &pb.HealthProbe{
			Start:    timestamppb.New(p.Start),
			End:      timestamppb.New(p.End),
			ExitCode: int32(p.ExitCode),
			// A proto3 string must be valid UTF-8 or the whole response fails.
			Output: strings.ToValidUTF8(p.Output, "\uFFFD"),
		})
	}
	return resp, nil
}

func (s *server) ScaleService(ctx context.Context, req *pb.ScaleServiceRequest) (_ *pb.ScaleServiceResponse, err error) {
	defer func() { audit(ctx, fmt.Sprintf("scale service %s to %d", req.Id, req.Replicas), "", err) }()
	if s.restrictions.DisableActions {
		return nil, errActionsDisabled
	}
	scaler, ok := s.service.(container.ServiceScaler)
	if !ok {
		return nil, status.Error(codes.FailedPrecondition, container.ErrNotSwarmManager.Error())
	}
	err = scaler.ScaleService(ctx, req.Id, req.Replicas)
	switch {
	case errors.Is(err, container.ErrNotSwarmManager):
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, container.ErrServiceNotReplicated):
		return nil, status.Error(codes.InvalidArgument, err.Error())
	case err != nil:
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &pb.ScaleServiceResponse{}, nil
}

func (s *server) UpdateService(ctx context.Context, req *pb.UpdateServiceRequest) (_ *pb.UpdateServiceResponse, err error) {
	defer func() { audit(ctx, "update service", req.Id, err) }()
	if s.restrictions.DisableActions {
		return nil, errActionsDisabled
	}
	return s.updateService(ctx, req.Id, "", false)
}

func (s *server) UpdateServiceToTag(ctx context.Context, req *pb.UpdateServiceToTagRequest) (_ *pb.UpdateServiceResponse, err error) {
	defer func() { audit(ctx, fmt.Sprintf("update service to %q", req.Tag), req.Id, err) }()
	if s.restrictions.DisableActions {
		return nil, errActionsDisabled
	}
	// Without a tag this would be an ordinary update nobody asked for.
	if req.Tag == "" {
		return nil, status.Error(codes.InvalidArgument, "tag is required")
	}
	return s.updateService(ctx, req.Id, req.Tag, false)
}

// CheckServiceUpdate changes nothing, so it answers with actions off too.
func (s *server) CheckServiceUpdate(ctx context.Context, req *pb.UpdateServiceRequest) (*pb.UpdateServiceResponse, error) {
	return s.updateService(ctx, req.Id, "", true)
}

func (s *server) updateService(ctx context.Context, id, tag string, check bool) (*pb.UpdateServiceResponse, error) {
	updater, ok := s.service.(container.ServiceUpdater)
	if !ok {
		return nil, status.Error(codes.FailedPrecondition, container.ErrNotSwarmManager.Error())
	}
	if err := updater.UpdateService(ctx, id, tag, check); err != nil {
		return nil, updateError(err)
	}
	return &pb.UpdateServiceResponse{}, nil
}

// updateError has the client tell a host that is no swarm manager from a failure.
func updateError(err error) error {
	if errors.Is(err, container.ErrNotSwarmManager) {
		return status.Error(codes.FailedPrecondition, err.Error())
	}
	if errors.Is(err, container.ErrServicePinned) {
		return status.Error(codes.InvalidArgument, err.Error())
	}
	if errors.Is(err, context.DeadlineExceeded) {
		// As a plain timeout it would read as a host that did not answer, and another
		// manager would be asked to roll the service again.
		return status.Error(codes.Internal, err.Error())
	}
	return err
}

func (s *server) InspectNetwork(ctx context.Context, req *pb.InspectNetworkRequest) (*pb.InspectNetworkResponse, error) {
	inspector, ok := s.service.(container.HostResourceInspector)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "this host has no networks to inspect")
	}
	n, err := inspector.InspectNetwork(ctx, req.Name)
	if errors.Is(err, errors.ErrUnsupported) {
		return nil, status.Error(codes.Unimplemented, err.Error())
	}
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return networkToProto(n), nil
}

func (s *server) InspectVolume(ctx context.Context, req *pb.InspectVolumeRequest) (*pb.InspectVolumeResponse, error) {
	inspector, ok := s.service.(container.HostResourceInspector)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "this host has no volumes to inspect")
	}
	v, err := inspector.InspectVolume(ctx, req.Name)
	if errors.Is(err, errors.ErrUnsupported) {
		return nil, status.Error(codes.Unimplemented, err.Error())
	}
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return volumeToProto(v), nil
}

func (s *server) ListReclaimable(ctx context.Context, _ *pb.ListReclaimableRequest) (*pb.ListReclaimableResponse, error) {
	lister, ok := s.service.(container.HostReclaimableLister)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "this host cannot prune")
	}
	items, err := lister.ListReclaimable(ctx)
	if errors.Is(err, errors.ErrUnsupported) {
		return nil, status.Error(codes.Unimplemented, err.Error())
	}
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	resp := &pb.ListReclaimableResponse{
		Images:  make([]*pb.ReclaimableImage, 0, len(items.Images)),
		Volumes: make([]*pb.ReclaimableVolume, 0, len(items.Volumes)),
	}
	for _, img := range items.Images {
		resp.Images = append(resp.Images, &pb.ReclaimableImage{Id: img.ID, Tags: img.Tags, Size: img.Size})
	}
	for _, v := range items.Volumes {
		resp.Volumes = append(resp.Volumes, &pb.ReclaimableVolume{Name: v.Name, Size: v.Size, Created: timestamppb.New(v.Created)})
	}
	return resp, nil
}

func (s *server) ContainerAction(ctx context.Context, in *pb.ContainerActionRequest) (_ *pb.ContainerActionResponse, err error) {
	defer func() { audit(ctx, strings.ToLower(in.Action.String()), in.ContainerId, err) }()
	if s.restrictions.DisableActions {
		return nil, errActionsDisabled
	}
	var action container.ContainerAction
	switch in.Action {
	case pb.ContainerAction_Start:
		action = container.Start

	case pb.ContainerAction_Stop:
		action = container.Stop

	case pb.ContainerAction_Restart:
		action = container.Restart

	case pb.ContainerAction_Remove:
		action = container.Remove

	default:
		return nil, status.Error(codes.InvalidArgument, "invalid action")
	}

	c, err := s.service.FindContainer(ctx, in.ContainerId, container.ContainerLabels{})
	if err != nil {
		return nil, status.Error(codes.NotFound, err.Error())
	}

	err = s.service.ContainerAction(ctx, c, action)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}

	return &pb.ContainerActionResponse{}, nil
}

func (s *server) UpdateContainer(req *pb.UpdateContainerRequest, out pb.AgentService_UpdateContainerServer) error {
	return s.updateContainer(req.ContainerId, "", out)
}

func (s *server) UpdateContainerToTag(req *pb.UpdateContainerToTagRequest, out pb.AgentService_UpdateContainerToTagServer) error {
	// Without a tag this would be an ordinary update nobody asked for.
	if req.Tag == "" {
		return status.Error(codes.InvalidArgument, "tag is required")
	}
	return s.updateContainer(req.ContainerId, req.Tag, out)
}

func (s *server) updateContainer(id, tag string, out grpc.ServerStreamingServer[pb.UpdateContainerProgress]) (err error) {
	action := "update"
	if tag != "" {
		action = fmt.Sprintf("update to %q", tag)
	}
	defer func() { audit(out.Context(), action, id, err) }()
	if s.restrictions.DisableActions {
		return errActionsDisabled
	}
	c, err := s.service.FindContainer(out.Context(), id, container.ContainerLabels{})
	if err != nil {
		return status.Error(codes.NotFound, err.Error())
	}

	progressCh := make(chan container.UpdateProgress)
	errCh := make(chan error, 1)

	go func() {
		_, err := s.service.UpdateContainer(out.Context(), c, tag, progressCh)
		errCh <- err
	}()

	return sendUpdateProgress(progressCh, errCh, out.Send)
}

func (s *server) RollbackContainer(req *pb.RollbackContainerRequest, out pb.AgentService_RollbackContainerServer) (err error) {
	defer func() { audit(out.Context(), "rollback", req.ContainerId, err) }()
	if s.restrictions.DisableActions {
		return errActionsDisabled
	}
	c, err := s.service.FindContainer(out.Context(), req.ContainerId, container.ContainerLabels{})
	if err != nil {
		return status.Error(codes.NotFound, err.Error())
	}

	progressCh := make(chan container.UpdateProgress)
	errCh := make(chan error, 1)

	go func() {
		errCh <- s.service.RollbackContainer(out.Context(), c, container.RollbackOptions{
			ExpectedFromDigest: req.ExpectedFromDigest,
		}, progressCh)
	}()

	return sendUpdateProgress(progressCh, errCh, out.Send)
}

// sendUpdateProgress forwards an update's or a rollback's progress to the
// stream until the service closes progressCh, then returns its error. The
// error is sent as a progress status too, so the client reads it from there.
// The service sends without giving up, so once the stream fails the rest is
// drained: a swap already under way finishes instead of blocking forever.
func sendUpdateProgress(progressCh <-chan container.UpdateProgress, errCh <-chan error, send func(*pb.UpdateContainerProgress) error) error {
	for progress := range progressCh {
		if err := send(&pb.UpdateContainerProgress{
			Status:  progress.Status,
			Layer:   progress.Layer,
			Current: progress.Current,
			Total:   progress.Total,
			Error:   progress.Error,
			Result:  updateResultToProto(progress.Result),
		}); err != nil {
			for range progressCh {
			}
			return err
		}
	}

	return updateError(<-errCh)
}

func (s *server) CheckImageUpdate(ctx context.Context, req *pb.CheckImageUpdateRequest) (*pb.CheckImageUpdateResponse, error) {
	c, err := s.service.FindContainer(ctx, req.ContainerId, container.ContainerLabels{})
	if err != nil {
		return nil, status.Error(codes.NotFound, err.Error())
	}

	result, err := s.service.CheckImageUpdate(ctx, c, req.Force)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}

	return &pb.CheckImageUpdateResponse{
		Status:         string(result.Status),
		Image:          result.Image,
		LocalDigest:    result.LocalDigest,
		RemoteDigest:   result.RemoteDigest,
		CheckedAt:      result.CheckedAt.UnixNano(),
		Reason:         result.Reason,
		CurrentVersion: result.CurrentVersion,
		LatestVersion:  result.LatestVersion,
		VersionReason:  result.VersionReason,
	}, nil
}

// terminalMessage represents a message from a terminal gRPC stream (exec or attach)
type terminalMessage interface {
	GetStdin() []byte
	GetResize() *pb.ResizePayload
}

// protoEventReader converts gRPC protobuf messages directly to ExecEvents (no JSON)
type protoEventReader struct {
	recv func() (terminalMessage, error)
}

func (r *protoEventReader) ReadEvent() (*container.ExecEvent, error) {
	msg, err := r.recv()
	if err != nil {
		return nil, err
	}

	if stdin := msg.GetStdin(); stdin != nil {
		return &container.ExecEvent{Type: "userinput", Data: string(stdin)}, nil
	} else if resize := msg.GetResize(); resize != nil {
		return &container.ExecEvent{Type: "resize", Width: uint(resize.Width), Height: uint(resize.Height)}, nil
	}

	// Skip unknown message types
	return r.ReadEvent()
}

// terminalStreamWriter adapts a gRPC terminal stream to io.Writer
type terminalStreamWriter struct {
	send func([]byte) error
}

func (w *terminalStreamWriter) Write(p []byte) (int, error) {
	if err := w.send(p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (s *server) ContainerExec(stream pb.AgentService_ContainerExecServer) (err error) {
	var containerID string
	defer func() { audit(stream.Context(), "exec end", containerID, err) }()
	if s.restrictions.DisableShell {
		return errShellDisabled
	}

	request, err := stream.Recv()
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}

	containerID = request.ContainerId

	c, err := s.service.FindContainer(stream.Context(), request.ContainerId, container.ContainerLabels{})
	if err != nil {
		return status.Error(codes.NotFound, err.Error())
	}

	reader := &protoEventReader{recv: func() (terminalMessage, error) { return stream.Recv() }}
	writer := &terminalStreamWriter{send: func(p []byte) error { return stream.Send(&pb.ContainerExecResponse{Stdout: p}) }}

	// A session can stay open for hours, or never return if the agent dies
	// under it, so its start is logged on its own.
	audit(stream.Context(), "exec start", containerID, nil)
	if err := s.service.Exec(stream.Context(), c, request.Command, reader, writer); err != nil {
		return status.Error(codes.Internal, err.Error())
	}

	return nil
}

func (s *server) ContainerAttach(stream pb.AgentService_ContainerAttachServer) (err error) {
	var containerID string
	defer func() { audit(stream.Context(), "attach end", containerID, err) }()
	if s.restrictions.DisableShell {
		return errShellDisabled
	}

	request, err := stream.Recv()
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}

	containerID = request.ContainerId

	c, err := s.service.FindContainer(stream.Context(), request.ContainerId, container.ContainerLabels{})
	if err != nil {
		return status.Error(codes.NotFound, err.Error())
	}

	reader := &protoEventReader{recv: func() (terminalMessage, error) { return stream.Recv() }}
	writer := &terminalStreamWriter{send: func(p []byte) error { return stream.Send(&pb.ContainerAttachResponse{Stdout: p}) }}

	// A session can stay open for hours, or never return if the agent dies
	// under it, so its start is logged on its own.
	audit(stream.Context(), "attach start", containerID, nil)
	if err := s.service.Attach(stream.Context(), c, reader, writer); err != nil {
		return status.Error(codes.Internal, err.Error())
	}

	return nil
}

func (s *server) UpdateNotificationConfig(ctx context.Context, req *pb.UpdateNotificationConfigRequest) (*pb.UpdateNotificationConfigResponse, error) {
	// Validate request sizes to prevent memory exhaustion
	const maxSubscriptions = 1000
	const maxDispatchers = 100
	if len(req.Subscriptions) > maxSubscriptions {
		return nil, status.Errorf(codes.InvalidArgument, "too many subscriptions: %d (max %d)", len(req.Subscriptions), maxSubscriptions)
	}
	if len(req.Dispatchers) > maxDispatchers {
		return nil, status.Errorf(codes.InvalidArgument, "too many dispatchers: %d (max %d)", len(req.Dispatchers), maxDispatchers)
	}

	// Convert proto subscriptions to types
	subscriptions := make([]types.SubscriptionConfig, len(req.Subscriptions))
	for i, sub := range req.Subscriptions {
		subscriptions[i] = types.SubscriptionConfig{
			ID:                  int(sub.Id),
			Name:                sub.Name,
			Enabled:             sub.Enabled,
			DispatcherID:        int(sub.DispatcherId),
			LogExpression:       sub.LogExpression,
			ContainerExpression: sub.ContainerExpression,
			MetricExpression:    sub.MetricExpression,
			Cooldown:            int(sub.Cooldown),
			SampleWindow:        int(sub.SampleWindow),
			Immediate:           sub.Immediate,
			EventExpression:     sub.EventExpression,
		}
	}

	// Convert proto dispatchers to types
	dispatchers := make([]types.DispatcherConfig, len(req.Dispatchers))
	for i, d := range req.Dispatchers {
		dispatchers[i] = types.DispatcherConfig{
			ID:       int(d.Id),
			Name:     d.Name,
			Type:     d.Type,
			URL:      d.Url,
			Template: d.Template,
			Headers:  d.Headers,
		}
	}

	// Call the handler (handler is responsible for persisting if needed)
	empty := len(subscriptions) == 0 && len(dispatchers) == 0
	if err := s.notificationConfigHandler.ApplyConfig(notification.RulesConfig, req.Version, empty, func() error {
		if err := s.notificationConfigHandler.HandleNotificationConfig(subscriptions, dispatchers); err != nil {
			return err
		}
		log.Info().Int("subscriptions", len(subscriptions)).Int("dispatchers", len(dispatchers)).Msg("Updated notification config from main server")
		return nil
	}); err != nil {
		log.Error().Err(err).Msg("Failed to handle notification config")
		return nil, status.Error(codes.Internal, err.Error())
	}

	return &pb.UpdateNotificationConfigResponse{}, nil
}

func (s *server) UpdateCloudConfig(ctx context.Context, req *pb.UpdateCloudConfigRequest) (*pb.UpdateCloudConfigResponse, error) {
	cc := req.CloudConfig
	empty := cc == nil || cc.ApiKey == ""
	err := s.notificationConfigHandler.ApplyConfig(notification.CloudLinkConfig, req.Version, empty, func() error {
		if empty {
			s.notificationConfigHandler.ClearCloudDispatcher()
			log.Info().Msg("Cleared cloud config from main server")
			return nil
		}
		var expiresAt *time.Time
		if cc.ExpiresAt != nil {
			t := cc.ExpiresAt.AsTime()
			expiresAt = &t
		}
		d, err := dispatcher.NewCloudDispatcher("Dozzle Cloud", cc.ApiKey, cc.Prefix, expiresAt)
		if err != nil {
			return err
		}
		s.notificationConfigHandler.SetCloudDispatcher(d)
		// After SetCloudDispatcher, which rebuilds the stored config from the
		// dispatcher and so cannot carry this itself.
		s.notificationConfigHandler.SetCloudStreamLogs(cc.StreamLogs)
		log.Info().Msg("Updated cloud config from main server")
		return nil
	})
	if err != nil {
		log.Error().Err(err).Msg("Failed to apply cloud config from broadcast")
		return nil, status.Error(codes.Internal, err.Error())
	}
	// Agents serve no chat, so only a swarm node has a use for it.
	if node, ok := s.notificationConfigHandler.(interface{ MergeUserRefSecret(string) }); ok && !empty {
		node.MergeUserRefSecret(req.UserRefSecret)
	}
	return &pb.UpdateCloudConfigResponse{}, nil
}

func (s *server) GetNotificationStats(ctx context.Context, req *pb.GetNotificationStatsRequest) (*pb.GetNotificationStatsResponse, error) {
	stats := s.notificationConfigHandler.GetNotificationStats()

	pbStats := make([]*pb.NotificationSubscriptionStats, len(stats))
	for i, s := range stats {
		pbStat := &pb.NotificationSubscriptionStats{
			SubscriptionId:        int32(s.SubscriptionID),
			TriggerCount:          s.TriggerCount,
			TriggeredContainerIds: s.TriggeredContainerIDs,
		}
		if s.LastTriggeredAt != nil {
			pbStat.LastTriggeredAt = timestamppb.New(*s.LastTriggeredAt)
		}
		pbStats[i] = pbStat
	}

	return &pb.GetNotificationStatsResponse{Stats: pbStats}, nil
}

func NewServer(service ClientService, certificates tls.Certificate, dozzleVersion string, notificationHandler NotificationConfigHandler, restrictions Restrictions) (*grpc.Server, error) {
	caCertPool := x509.NewCertPool()
	c, err := x509.ParseCertificate(certificates.Certificate[0])
	if err != nil {
		return nil, fmt.Errorf("failed to parse certificate: %w", err)
	}
	caCertPool.AddCert(c)

	// Create the TLS configuration
	tlsConfig := &tls.Config{
		Certificates: []tls.Certificate{certificates},
		ClientCAs:    caCertPool,
		ClientAuth:   tls.RequireAndVerifyClientCert, // Require client certificates
	}

	// Create the gRPC server with the credentials
	creds := credentials.NewTLS(tlsConfig)

	grpcServer := grpc.NewServer(
		grpc.Creds(creds),
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{
			MinTime:             15 * time.Second,
			PermitWithoutStream: true,
		}),
	)
	pb.RegisterAgentServiceServer(grpcServer, newServer(service, dozzleVersion, notificationHandler, restrictions))

	return grpcServer, nil
}

func logEventToPb(event *container.LogEvent) *pb.LogEvent {
	var message *anypb.Any

	if event.Message == nil {
		log.Fatal().Interface("event", event).Msg("agent server: message is nil. This should not happen.")
	}

	switch data := event.Message.(type) {
	case string:
		message, _ = anypb.New(&pb.SingleMessage{
			Message: data,
		})

	case []container.LogFragment:
		fragments := make([]*pb.LogFragment, len(data))
		for i, f := range data {
			fragments[i] = &pb.LogFragment{
				Message:         f.Message,
				TimestampPrefix: int32(f.TimestampPrefix),
			}
		}
		message, _ = anypb.New(&pb.GroupMessage{
			Fragments: fragments,
		})

	case container.Fields[any]:
		message, _ = anypb.New(&pb.ComplexMessage{
			Data: fieldsToJSONBytes(data),
		})
	case container.Fields[string]:
		message, _ = anypb.New(&pb.ComplexMessage{
			Data: fieldsToJSONBytes(data),
		})

	default:
		log.Error().Type("message", event.Message).Msg("agent server: unknown message type")
	}

	return &pb.LogEvent{
		Message:         message,
		Timestamp:       timestamppb.New(time.Unix(event.Timestamp, 0)),
		Id:              event.Id,
		ContainerId:     event.ContainerID,
		Level:           event.Level,
		Stream:          event.Stream,
		Type:            string(event.Type),
		RawMessage:      string(event.RawMessage),
		TimestampPrefix: int32(event.TimestampPrefix),
	}
}

func fieldsToJSONBytes[T any](data container.Fields[T]) []byte {
	b, _ := data.MarshalJSON()
	return b
}
