package docker

import (
	"context"
	"fmt"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/imagecheck"
	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"
	"github.com/rs/zerolog/log"
)

// scaleTimeout bounds the service update once it is detached from the request.
const scaleTimeout = 30 * time.Second

// ScaleService sets a replicated swarm service's replica count, the same as
// `docker service scale`. Nothing else in the spec changes, and the inspected
// version is sent back so a concurrent update makes this one fail rather than
// silently undoing it.
func (d *Client) ScaleService(ctx context.Context, id string, replicas uint64) error {
	svc, err := d.inspectService(ctx, id)
	if err != nil {
		return err
	}
	if svc.Spec.Mode.Replicated == nil {
		return container.ErrServiceNotReplicated
	}

	svc.Spec.Mode.Replicated.Replicas = &replicas
	// A client that disconnects must not cancel an update the daemon may
	// already have begun, but a manager that never answers (raft without
	// quorum) must not hold the request forever either.
	updateCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), scaleTimeout)
	defer cancel()
	options := client.ServiceUpdateOptions{Version: svc.Version, Spec: svc.Spec}
	if _, err := d.cli.ServiceUpdate(updateCtx, svc.ID, options); err != nil {
		return fmt.Errorf("could not scale service %s: %w", svc.Spec.Name, err)
	}

	log.Info().Str("service", svc.Spec.Name).Uint64("replicas", replicas).Msg("scaled swarm service")
	return nil
}

// UpdateService starts a service's tasks again on the image in its spec, which each
// node pulls first.
func (d *Client) UpdateService(ctx context.Context, id string) error {
	svc, err := d.inspectService(ctx, id)
	if err != nil {
		return err
	}
	if svc.Spec.TaskTemplate.ContainerSpec == nil {
		return fmt.Errorf("service %s has no container spec", svc.Spec.Name)
	}

	svc.Spec.TaskTemplate.ForceUpdate++
	// Detached for the same reason as a scale.
	updateCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), scaleTimeout)
	defer cancel()
	_, err = d.cli.ServiceUpdate(updateCtx, svc.ID, client.ServiceUpdateOptions{
		Version:             svc.Version,
		Spec:                svc.Spec,
		EncodedRegistryAuth: imagecheck.PullAuth(svc.Spec.TaskTemplate.ContainerSpec.Image),
	})
	return err
}

// inspectService reads a service to change it.
//
// Whether this engine can do it is the engine's answer, not the Info read when
// the client was built: a node promoted or demoted since then would be wrong.
// A worker or a node outside any swarm answers 503, a manager of another
// swarm 404, and a remote host may not answer at all. Each means the caller
// should ask the next host.
func (d *Client) inspectService(ctx context.Context, id string) (swarm.Service, error) {
	result, err := d.cli.ServiceInspect(ctx, id, client.ServiceInspectOptions{})
	if cerrdefs.IsUnavailable(err) || cerrdefs.IsNotFound(err) || client.IsErrConnectionFailed(err) {
		return swarm.Service{}, fmt.Errorf("%w: %w", container.ErrNotSwarmManager, err)
	}
	if err != nil {
		return swarm.Service{}, fmt.Errorf("could not inspect service %s: %w", id, err)
	}
	return result.Service, nil
}
