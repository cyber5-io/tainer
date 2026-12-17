package pod

import (
	"context"

	"github.com/cyber5-io/tainer/pkg/tainer/engine"
	"github.com/cyber5-io/tainer/pkg/tainer/router"
)

// Destroy force-removes the pod's containers and refreshes the router so the
// pod's site block leaves the Caddyfile. Nothing else is touched: the pod
// stays registered with its pod-id slot, and its files and secrets stay put,
// so `tainer start` brings it back and it lists as stopped meanwhile.
// Removing a pod for good is `tainer delete`.
func Destroy(ctx context.Context, eng *engine.Client, podName string) error {
	p, err := Get(ctx, eng, podName)
	if err != nil {
		return err
	}
	if p != nil {
		for _, c := range p.Containers {
			if err := removeErr(podName, c, "remove", eng.Remove(ctx, c.Name, true)); err != nil {
				return err
			}
		}
	}
	all, err := List(ctx, eng)
	if err != nil {
		return err
	}
	endpoints, err := buildEndpoints(ctx, eng, runningOnly(all))
	if err != nil {
		return err
	}
	return router.UpdateConfig(ctx, eng, endpoints)
}
