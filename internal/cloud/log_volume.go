package cloud

import (
	"context"
	"fmt"

	pb "github.com/amir20/dozzle/proto/cloud"
	"google.golang.org/grpc/metadata"
)

// LogVolume is how many lines Cloud stored for some containers over time.
type LogVolume struct {
	Volume []SearchVolumeBucket `json:"volume"`
	StepNs int64                `json:"stepNs"`
	// Containers says when each one's oldest stored line was written, oldest first.
	Containers []LogVolumeContainer `json:"containers"`
}

type LogVolumeContainer struct {
	ID      string `json:"id"`
	FirstNs int64  `json:"first"`
}

// GetLogVolume counts the stored lines of an app's containers, over everything
// Cloud still has of them. Cloud scopes the ids to this instance.
func (c *Client) GetLogVolume(ctx context.Context, containerIDs []string) (*LogVolume, error) {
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
	resp, err := client.GetLogVolume(metadata.NewOutgoingContext(ctx, metadata.Pairs(mdPairs...)),
		&pb.GetLogVolumeRequest{ContainerIds: containerIDs})
	if err != nil {
		return nil, fmt.Errorf("cloud: log volume: %w", err)
	}
	out := &LogVolume{Volume: []SearchVolumeBucket{}, StepNs: resp.GetStepNs(), Containers: []LogVolumeContainer{}}
	for _, b := range resp.GetVolume() {
		out.Volume = append(out.Volume, SearchVolumeBucket{TimestampNs: b.GetTimestampNs(), Level: b.GetLevel(), Count: b.GetCount()})
	}
	for _, c := range resp.GetContainers() {
		out.Containers = append(out.Containers, LogVolumeContainer{ID: c.GetContainerId(), FirstNs: c.GetFirstTsNs()})
	}
	return out, nil
}
