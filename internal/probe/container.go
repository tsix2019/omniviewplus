package probe

import (
	"context"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

func init() {
	executors["container"] = (*Runner).runContainer
}

// runContainer passes when the container is running and its health check, if
// it has one, is not "unhealthy". It asks the local container runtime only
// (one read-only inspect call), never a network target, so the allowlist
// does not apply.
func (r *Runner) runContainer(ctx context.Context, spec *ovpv1.ProbeSpec) Result {
	if r.Containers == nil {
		return Result{Detail: "container: no container runtime available"}
	}
	name := spec.GetTarget()
	// The pattern of ProbeSpec validation and the containers collector: the
	// name ends up in the path of the inspect request.
	if !validate.ContainerName(name) {
		return Result{Detail: "container: invalid container name"}
	}
	state, health, err := r.Containers.InspectContainer(ctx, name)
	if err != nil {
		return r.fail("container", err)
	}
	if state != "running" {
		return Result{Detail: "container state: " + state}
	}
	if health == "unhealthy" {
		return Result{Detail: "container health: unhealthy"}
	}
	detail := "running"
	if health != "" {
		detail += ", " + health
	}
	return Result{OK: true, Detail: detail}
}
