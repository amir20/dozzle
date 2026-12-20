package cloud

import (
	"context"
	"fmt"
	"time"

	"github.com/amir20/dozzle/internal/container"
	pb "github.com/amir20/dozzle/proto/cloud"
	"github.com/rs/zerolog/log"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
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
	records.Seed(recentRecords(resp.GetContainers()), live)
	return true
}

func recentRecords(containers []*pb.RecentContainer) []container.RemovedContainer {
	out := make([]container.RemovedContainer, 0, len(containers))
	for _, c := range containers {
		var exit *int
		if c.ExitCode != nil {
			code := int(c.GetExitCode())
			exit = &code
		}
		out = append(out, container.FromCloud(c.GetContainerId(), c.GetName(), c.GetHostId(), c.GetImage(), c.GetGroup(),
			time.Unix(0, c.GetLastLogTsNs()), exit, c.GetOomKilled(), fromUnixNano(c.GetFinishedAtNs()), fromUnixNano(c.GetRemovedAtNs())))
	}
	return out
}

// RemovedQuery narrows ListRemoved: one name exactly, or a part of one, a page
// at a time, newest first. Exclude is the containers still present.
type RemovedQuery struct {
	Name    string
	Query   string
	Limit   int32
	Before  int64
	Exclude []string
}

// RemovedPage is one page of the containers Cloud remembers, from Cloud's own
// record of what this instance reported, as far back as the plan keeps logs.
type RemovedPage struct {
	Containers []container.RemovedContainer `json:"containers"`
	// Total is the matches from this page on, this page included.
	Total int `json:"total"`
	// NextBefore is Before for the next page, 0 when this is the last.
	NextBefore int64 `json:"nextBefore,omitempty"`
	// WindowNs is how far back Cloud looked: the plan decides it.
	WindowNs int64 `json:"windowNs"`
}

// ListRemoved asks Cloud for one page of the containers this instance ran
// lately. Cloud decides how far back that goes; the caller drops what is still
// here and confines it to what the requesting user may see.
func (c *Client) ListRemoved(ctx context.Context, q RemovedQuery) (*RemovedPage, error) {
	apiKey := c.apiKeyFunc()
	if apiKey == "" {
		return nil, ErrNotConfigured
	}
	client, err := c.unaryServiceClient()
	if err != nil {
		return nil, err
	}
	mdPairs := []string{"x-api-key", apiKey}
	if c.instanceID != "" {
		mdPairs = append(mdPairs, "x-instance-id", c.instanceID)
	}
	resp, err := client.ListRecentContainers(metadata.NewOutgoingContext(ctx, metadata.Pairs(mdPairs...)), &pb.ListRecentContainersRequest{
		// Ignored by a Cloud that pages; it bounds what an older one scans before Dozzle drops it.
		SinceTsNs: time.Now().Add(-container.RemovedKeepFor).UnixNano(),
		Name:      q.Name, Query: q.Query, Limit: q.Limit, BeforeTsNs: q.Before, ExcludeContainerIds: q.Exclude,
	})
	if err != nil {
		return nil, fmt.Errorf("cloud: removed containers: %w", err)
	}
	return &RemovedPage{
		Containers: recentRecords(resp.GetContainers()),
		Total:      int(resp.GetTotal()),
		NextBefore: resp.GetNextBeforeTsNs(),
		WindowNs:   resp.GetWindowNs(),
	}, nil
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
