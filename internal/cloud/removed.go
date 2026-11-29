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
		seeded = append(seeded, container.FromCloud(c.GetContainerId(), c.GetName(), c.GetHostId(), c.GetImage(), c.GetGroup(), time.Unix(0, c.GetLastLogTsNs())))
	}
	records.Seed(seeded, live)
	return true
}
