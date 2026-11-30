package cloud

import (
	"context"
	"time"

	"github.com/amir20/dozzle/internal/container"
	pb "github.com/amir20/dozzle/proto/cloud"
	"github.com/rs/zerolog/log"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// liveContainers lists the containers still here, whatever their state.
type liveContainers interface {
	ListAllContainers(labels container.ContainerLabels) ([]container.Container, []error)
}

// seedRemoved lists again the containers removed before this process started:
// Dozzle remembers removals only in memory, while Cloud knows every container it
// holds logs for. What is still here is left out. It reports whether the list was
// read, so a failed attempt is tried again on the next connect.
func seedRemoved(ctx context.Context, client pb.CloudToolServiceClient, hs liveContainers, labels container.ContainerLabels, records *container.RemovedRecords) bool {
	since := time.Now().Add(-container.RemovedKeepFor)
	resp, err := client.ListRecentContainers(ctx, &pb.ListRecentContainersRequest{SinceTsNs: since.UnixNano()})
	if err != nil {
		// An older Cloud never will have the list: asking again would not help.
		if status.Code(err) == codes.Unimplemented {
			return true
		}
		log.Debug().Err(err).Msg("cloud: could not list recent containers")
		return false
	}
	// A host that failed to list is left out of live, so its containers could read as
	// removed. Better to list none than ghosts.
	live, errs := hs.ListAllContainers(labels)
	if len(errs) > 0 {
		return false
	}
	seeded := make([]container.RemovedContainer, 0, len(resp.GetContainers()))
	for _, c := range resp.GetContainers() {
		var exit *int
		if c.ExitCode != nil {
			code := int(c.GetExitCode())
			exit = &code
		}
		seeded = append(seeded, container.FromCloud(c.GetContainerId(), c.GetName(), c.GetHostId(), c.GetImage(), c.GetGroup(),
			time.Unix(0, c.GetLastLogTsNs()), exit, c.GetOomKilled(), fromUnixNano(c.GetFinishedAtNs()), fromUnixNano(c.GetRemovedAtNs())))
	}
	records.Seed(seeded, live)
	return true
}

// pushRemovals sends Cloud every removal Dozzle records, with how it ended, so a
// restarted Dozzle can list them again (seedRemoved). Each connection sends what is
// held, removals made while the link was down included; Cloud keeps one row a
// container, so a repeat changes nothing.
func pushRemovals(ctx context.Context, records *container.RemovedRecords, labels container.ContainerLabels, send func(*pb.ToolResponse) error) {
	// shortcut: a label-scoped link pushes no removals, since a record names only its group, not the labels to check; send them if scoped links need it.
	if labels.Exists() {
		return
	}
	changed := make(chan struct{}, 1)
	records.Subscribe(ctx, changed)
	sent := map[string]bool{}
	for {
		// Only what records still holds, so sent stays within its cap.
		next := map[string]bool{}
		for _, r := range records.List() {
			// Read back from Cloud with nothing new to tell it.
			if sent[r.ID] || r.FromCloud {
				next[r.ID] = sent[r.ID]
				continue
			}
			if err := send(&pb.ToolResponse{Type: &pb.ToolResponse_ContainerRemoved{ContainerRemoved: removedProto(r)}}); err != nil {
				// The connection is going; the next one sends what is held.
				log.Debug().Err(err).Str("container", r.Name).Msg("cloud: removal send failed")
				return
			}
			next[r.ID] = true
		}
		sent = next
		select {
		case <-ctx.Done():
			return
		case <-changed:
		}
	}
}

func removedProto(r container.RemovedContainer) *pb.ContainerRemoved {
	m := &pb.ContainerRemoved{
		Host: r.Host, ContainerId: r.ID, Name: r.Name, Image: r.Image, Group: r.Group,
		OomKilled: r.OOMKilled, FinishedAt: unixNano(r.FinishedAt), RemovedAt: unixNano(r.RemovedAt),
	}
	if r.ExitCode != nil {
		code := int32(*r.ExitCode)
		m.ExitCode = &code
	}
	return m
}
