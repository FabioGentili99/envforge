package executor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/FabioGentili99/envforge/internal/build"
	"github.com/FabioGentili99/envforge/internal/host"
	"github.com/FabioGentili99/envforge/internal/labels"
	"github.com/FabioGentili99/envforge/internal/network"
	"github.com/FabioGentili99/envforge/internal/spec"
)

// ErrAlreadyExists is returned by Up when the environment already has resources.
// Environments are immutable (ADR-0006): run Down first.
var ErrAlreadyExists = errors.New("environment already exists")

// Defaults for Executor fields left at their zero value.
const (
	DefaultStartTimeout = 5 * time.Minute
	DefaultPollInterval = 500 * time.Millisecond
	pullConcurrency     = 3
)

// Executor applies specs to a single Docker host.
type Executor struct {
	Docker host.Docker
	// Out receives human-readable progress messages. May be nil.
	Out io.Writer
	// Builder builds images of build nodes (default: docker buildx).
	Builder build.Builder
	// KeepOnFailure skips the rollback when Up fails, for debugging.
	KeepOnFailure bool
	// StartTimeout bounds the time for all nodes to become ready.
	StartTimeout time.Duration
	// PollInterval is how often readiness is checked.
	PollInterval time.Duration
	// Started, if set, is called by Up once it has checked that the
	// environment doesn't exist yet, right before it changes anything.
	Started func()

	mu sync.Mutex // serializes writes to Out from concurrent goroutines
}

// ContainerName returns the container name of a node, e.g. "hello-server".
func ContainerName(env, node string) string { return env + "-" + node }

// Up creates the environment:
//
//  1. make all images available (parallel pulls and builds), before creating anything,
//  2. create the network,
//  3. create all containers,
//  4. start each node as soon as its dependencies are ready.
//
// If any step after 1 fails, everything created so far is removed (unless KeepOnFailure).
func (e *Executor) Up(ctx context.Context, s *spec.Spec) (err error) {
	existing, err := e.containers(ctx, s.Name)
	if err != nil {
		return err
	}
	if len(existing) > 0 {
		return fmt.Errorf("%w: %q has %d container(s), run 'envforge down' first", ErrAlreadyExists, s.Name, len(existing))
	}
	e.logf("Creating environment %q\n", s.Name)
	if e.Started != nil {
		e.Started()
	}

	if err := e.prepareImages(ctx, s); err != nil {
		return err
	}

	var newVolumes []string
	defer func() {
		if err == nil || e.KeepOnFailure {
			return
		}
		e.logf("✗ failed, rolling back...\n")
		// Use a context that survives cancellation: ctx may be the one that was cancelled (Ctrl+C).
		rbCtx := context.WithoutCancel(ctx)
		// Remove only the volumes this run created: pre-existing ones hold user data.
		rbErr := errors.Join(e.Down(rbCtx, s.Name, DownOptions{}), e.removeVolumes(rbCtx, newVolumes))
		if rbErr != nil {
			err = errors.Join(err, fmt.Errorf("rollback: %w", rbErr))
		}
	}()

	netID, err := network.Ensure(ctx, e.Docker, s.Name)
	if err != nil {
		return err
	}
	e.logf("✓ network %s\n", network.Name(s.Name))

	if newVolumes, err = e.ensureVolumes(ctx, s); err != nil {
		return err
	}

	ids := make(map[string]string, len(s.Nodes))
	for _, n := range s.Nodes {
		if ids[n.Name], err = e.createNode(ctx, s, netID, n); err != nil {
			return err
		}
	}
	e.logf("✓ created %d containers\n", len(ids))

	return e.startAll(ctx, s, ids)
}

// DownOptions controls what Down removes.
type DownOptions struct {
	// RemoveVolumes also deletes the environment's named volumes and their data.
	RemoveVolumes bool
}

// Down removes every container and the network of an environment, and its
// named volumes if requested. It only relies on labels, so it also works
// without the original spec.
func (e *Executor) Down(ctx context.Context, env string, opts DownOptions) error {
	ctrs, err := e.containers(ctx, env)
	if err != nil {
		return err
	}
	var errs []error
	for _, c := range ctrs {
		_, err := e.Docker.ContainerRemove(ctx, c.ID, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
		if err != nil && !cerrdefs.IsNotFound(err) {
			errs = append(errs, fmt.Errorf("remove node %s: %w", c.Labels[labels.Node], err))
			continue
		}
		e.logf("✓ removed node %s\n", c.Labels[labels.Node])
	}
	removed, err := network.Remove(ctx, e.Docker, env)
	if err != nil {
		errs = append(errs, err)
	} else if removed {
		e.logf("✓ removed network %s\n", network.Name(env))
	}

	vols, err := e.volumes(ctx, env)
	switch {
	case err != nil:
		errs = append(errs, err)
	case opts.RemoveVolumes:
		errs = append(errs, e.removeVolumes(ctx, vols))
	case len(vols) > 0:
		e.logf("  kept %d volume(s) with their data: %v (delete with: envforge down --volumes)\n", len(vols), vols)
	}
	return errors.Join(errs...)
}

// containers lists all containers (running or not) of an environment.
func (e *Executor) containers(ctx context.Context, env string) ([]container.Summary, error) {
	res, err := e.Docker.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: labels.EnvFilter(env)})
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}
	return res.Items, nil
}

func (e *Executor) logf(format string, args ...any) {
	if e.Out == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	fmt.Fprintf(e.Out, format, args...)
}

func (e *Executor) startTimeout() time.Duration {
	if e.StartTimeout > 0 {
		return e.StartTimeout
	}
	return DefaultStartTimeout
}

func (e *Executor) pollInterval() time.Duration {
	if e.PollInterval > 0 {
		return e.PollInterval
	}
	return DefaultPollInterval
}
