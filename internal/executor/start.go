package executor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	"golang.org/x/sync/errgroup"

	"github.com/FabioGentili99/envforge/internal/spec"
)

// startAll starts every node as soon as all of its dependencies are ready.
//
// Each node gets a goroutine and a "ready" channel. A goroutine waits for the
// ready channels of its dependencies, starts its container, waits for it to
// become ready and then closes its own channel, which releases its dependents.
// Independent branches of the graph therefore start in parallel.
//
// The first failure cancels the shared context, so every other goroutine stops.
func (e *Executor) startAll(ctx context.Context, s *spec.Spec, ids map[string]string) error {
	ctx, cancel := context.WithTimeout(ctx, e.startTimeout())
	defer cancel()

	ready := make(map[string]chan struct{}, len(s.Nodes))
	for _, n := range s.Nodes {
		ready[n.Name] = make(chan struct{})
	}

	g, gctx := errgroup.WithContext(ctx)
	for _, n := range s.Nodes {
		g.Go(func() error {
			for _, dep := range n.DependsOn {
				select {
				case <-ready[dep]:
				case <-gctx.Done():
					return gctx.Err()
				}
			}
			if len(n.DependsOn) > 0 {
				e.logf("  %s: dependencies ready (%s)\n", n.Name, strings.Join(n.DependsOn, ", "))
			}
			if _, err := e.forID(ids[n.Name]).ContainerStart(gctx, ids[n.Name], client.ContainerStartOptions{}); err != nil {
				return fmt.Errorf("start node %s: %w", n.Name, err)
			}
			if err := e.waitReady(gctx, n.Name, ids[n.Name]); err != nil {
				return err
			}
			close(ready[n.Name])
			return nil
		})
	}

	err := g.Wait()
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("nodes not ready within %s (raise it with --timeout): %w", e.startTimeout(), err)
	}
	return err
}

// waitReady polls the container until it is ready:
//   - healthy, if it has a healthcheck (from the spec or from its image),
//   - running, otherwise.
//
// It fails fast if the container exits or becomes unhealthy.
func (e *Executor) waitReady(ctx context.Context, node, id string) error {
	start := time.Now()
	ticker := time.NewTicker(e.pollInterval())
	defer ticker.Stop()
	announced := false

	for {
		res, err := e.forID(id).ContainerInspect(ctx, id, client.ContainerInspectOptions{})
		if err != nil {
			return fmt.Errorf("inspect node %s: %w", node, err)
		}
		st := res.Container.State
		switch {
		case st == nil:
			// not reported yet, keep polling
		case !st.Running && !st.Restarting:
			return fmt.Errorf("node %s exited with code %d before becoming ready%s", node, st.ExitCode, e.lastLogs(ctx, id))
		case st.Health == nil:
			e.logf("✓ %s running\n", node)
			return nil
		case st.Health.Status == container.Healthy:
			e.logf("✓ %s healthy after %s\n", node, time.Since(start).Round(100*time.Millisecond))
			return nil
		case st.Health.Status == container.Unhealthy:
			return fmt.Errorf("node %s is unhealthy%s%s", node, lastHealthOutput(st.Health), e.lastLogs(ctx, id))
		default:
			if !announced {
				e.logf("… %s started, waiting until healthy\n", node)
				announced = true
			}
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for node %s: %w", node, ctx.Err())
		case <-ticker.C:
		}
	}
}

// lastHealthOutput returns the output of the most recent failed health check.
func lastHealthOutput(h *container.Health) string {
	for i := len(h.Log) - 1; i >= 0; i-- {
		if r := h.Log[i]; r != nil && r.ExitCode != 0 {
			return fmt.Sprintf(": last check exited %d: %s", r.ExitCode, strings.TrimSpace(r.Output))
		}
	}
	return ""
}
