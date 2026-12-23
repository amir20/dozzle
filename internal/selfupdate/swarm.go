package selfupdate

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/container/docker/swap"
	"github.com/amir20/dozzle/internal/imagecheck"
	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"
	"github.com/rs/zerolog/log"
)

// A swarm task is never swapped by the helper: the manager would reschedule the
// task it thinks is missing and fight the replacement. Swarm already knows how
// to roll a service onto a new image, with its own restart and rollback
// policies, so Dozzle just asks it to.

const (
	swarmTaskNameLabel = "com.docker.swarm.task.name"

	// ReasonSwarmWorker means Dozzle is a swarm task on a worker node. Only a
	// manager can update a service, and a worker's engine refuses the call.
	ReasonSwarmWorker = "swarm-worker"
	// ReasonPinnedStack means the stack file names a digest, see swap.StackPinned.
	ReasonPinnedStack = "pinned-stack"
)

// recentServiceUpdate is how long after a service was last updated another
// update to the same image is treated as a duplicate. Every task of a global
// service, or several replicas, can reach the scheduled minute together.
const recentServiceUpdate = 10 * time.Minute

// SwarmPrimary reports whether this task should be the one that runs the
// schedule. A replicated service's tasks are named service.slot.id, and only
// slot 1 goes ahead. A global service's tasks are named service.node.id, with
// no slot to choose by, so each goes ahead and the recent-update guard in the
// update itself keeps it to one rollout.
func SwarmPrimary(labels map[string]string) bool {
	parts := strings.Split(labels[swarmTaskNameLabel], ".")
	if len(parts) < 3 {
		return true
	}
	slot := parts[len(parts)-2]
	for _, r := range slot {
		if r < '0' || r > '9' {
			return true
		}
	}
	return slot == "1"
}

// updateService rolls the service onto ref. ForceUpdate makes swarm replace
// the tasks even when the spec's image string did not change, which is the
// normal case for a moving tag.
func updateService(ctx context.Context, cli dockerAPI, serviceID, ref string, progress func(container.UpdateProgress)) (bool, error) {
	fail := func(format string, args ...any) (bool, error) {
		err := fmt.Errorf(format, args...)
		progress(container.UpdateProgress{Status: container.UpdateError, Error: err.Error()})
		return false, err
	}

	if serviceID == "" {
		return fail("service update failed: task has no service id")
	}
	result, err := cli.ServiceInspect(ctx, serviceID, client.ServiceInspectOptions{})
	if err != nil {
		return fail("service update failed: %w", err)
	}
	svc := result.Service
	if swap.StackPinned(svc.Spec.Labels) {
		return fail("service update failed: %w", container.ErrServicePinned)
	}
	if svc.UpdateStatus != nil && svc.UpdateStatus.State == swarm.UpdateStateUpdating {
		return fail("an update of this service is already in progress")
	}
	if svc.Spec.TaskTemplate.ContainerSpec == nil {
		return fail("service update failed: service has no container spec")
	}
	if swap.TaskImageRef(svc.Spec.TaskTemplate.ContainerSpec.Image) == ref && time.Since(svc.UpdatedAt) < recentServiceUpdate {
		log.Info().Str("service", serviceID).Time("updatedAt", svc.UpdatedAt).Msg("self-update: service was updated moments ago, not starting another rollout")
		progress(container.UpdateProgress{Status: container.UpdateDone})
		return true, nil
	}

	progress(container.UpdateProgress{Status: container.UpdateRecreating})
	svc.Spec.TaskTemplate.ContainerSpec.Image = ref
	svc.Spec.TaskTemplate.ForceUpdate++
	// The manager has to answer before this returns, so a client that
	// disconnects must not cancel a rollout the daemon may already have begun.
	options := client.ServiceUpdateOptions{Version: svc.Version, Spec: svc.Spec, EncodedRegistryAuth: imagecheck.PullAuth(ref)}
	if _, err := cli.ServiceUpdate(context.WithoutCancel(ctx), serviceID, options); err != nil {
		return fail("service update failed: %w", err)
	}
	log.Info().Str("service", serviceID).Str("image", ref).Msg("self-update: asked the swarm manager to roll the service onto the new image")
	progress(container.UpdateProgress{Status: container.UpdateDone})
	return true, nil
}

// SwarmServiceID is the id of the service a swarm task belongs to, or "".
func SwarmServiceID(labels map[string]string) string {
	return labels[container.SwarmServiceIDLabel]
}

// SwarmReason is why the service cannot be updated from here, or "" when it can.
func SwarmReason(ctx context.Context, serviceID string) string {
	cli, err := newClient(ctx)
	if err != nil {
		return ReasonSwarmWorker
	}
	defer cli.Close()
	return swarmReason(ctx, cli, serviceID)
}

// swarmReason takes any failed inspect for a worker, whose engine refuses it.
func swarmReason(ctx context.Context, cli dockerAPI, serviceID string) string {
	if serviceID == "" {
		return ReasonSwarmWorker
	}
	result, err := cli.ServiceInspect(ctx, serviceID, client.ServiceInspectOptions{})
	if err != nil {
		return ReasonSwarmWorker
	}
	if swap.StackPinned(result.Service.Spec.Labels) {
		return ReasonPinnedStack
	}
	return ""
}
