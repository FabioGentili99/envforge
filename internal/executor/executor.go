package executor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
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

// Executor applies specs to the local Docker host and, for nodes placed on
// remote hosts (ADR-0038, ADR-0039), to their Docker daemons.
type Executor struct {
	// Docker is the local daemon (host "local").
	Docker host.Docker
	// Remote holds a client per remote host the environment uses.
	Remote map[string]host.Docker
	// Addresses maps host names (including "local") to the IP other hosts
	// reach their published ports at. Needed when nodes span several hosts.
	Addresses map[string]string
	// Out receives human-readable progress messages. May be nil.
	Out io.Writer
	// Builder builds images of build nodes (default: docker buildx).
	Builder build.Builder
	// HostBuilders build the images of nodes on remote hosts, on those hosts.
	HostBuilders map[string]build.Builder
	// KeepOnFailure skips the rollback when Up fails, for debugging.
	KeepOnFailure bool
	// StartTimeout bounds the time for all nodes to become ready.
	StartTimeout time.Duration
	// PollInterval is how often readiness is checked.
	PollInterval time.Duration
	// Started, if set, is called by Up once it has checked that the
	// environment doesn't exist yet, right before it changes anything.
	Started func()

	mu   sync.Mutex             // serializes writes to Out and access to byID
	byID map[string]host.Docker // container ID -> its daemon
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
	if err := e.checkRemote(s); err != nil {
		return err
	}
	e.logf("Creating environment %q\n", s.Name)
	if e.Started != nil {
		e.Started()
	}

	if err := e.prepareImages(ctx, s); err != nil {
		return err
	}

	var newVolumes []hostVolume
	defer func() {
		if err == nil || e.KeepOnFailure {
			return
		}
		e.logf("✗ failed, rolling back...\n")
		// Use a context that survives cancellation: ctx may be the one that was cancelled (Ctrl+C).
		rbCtx := context.WithoutCancel(ctx)
		// Remove only the volumes this run created: pre-existing ones hold user data.
		rbErr := errors.Join(e.Down(rbCtx, s.Name, DownOptions{Kill: true}), e.removeVolumes(rbCtx, newVolumes))
		if rbErr != nil {
			err = errors.Join(err, fmt.Errorf("rollback: %w", rbErr))
		}
	}()

	netIDs := map[string]string{} // host -> network ID: one bridge network per host
	for _, h := range hostsOf(s) {
		d, err := e.client(h)
		if err != nil {
			return err
		}
		if netIDs[h], err = network.Ensure(ctx, d, s.Name); err != nil {
			return fmt.Errorf("host %s: %w", h, err)
		}
		e.logf("✓ network %s%s\n", network.Name(s.Name), onHost(h))
	}

	if newVolumes, err = e.ensureVolumes(ctx, s); err != nil {
		return err
	}

	ids := make(map[string]string, len(s.Nodes))
	for _, n := range s.Nodes {
		if ids[n.Name], err = e.createNode(ctx, s, netIDs[n.HostName()], n); err != nil {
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
	// Kill skips the graceful stop (used by the rollback of a failed up).
	Kill bool
}

// Down removes every container and the network of an environment, and its
// named volumes if requested. It only relies on labels, so it also works
// without the original spec.
//
// Running nodes are first stopped in parallel with SIGTERM, so they can shut
// down cleanly (flush buffers, commit offsets); Docker sends SIGKILL to those
// still running after the container's stop timeout (10s by default).
func (e *Executor) Down(ctx context.Context, env string, opts DownOptions) error {
	ctrs, err := e.containers(ctx, env)
	if err != nil {
		return err
	}
	if !opts.Kill {
		// Active chaos faults first: their helpers revert the fault when stopped.
		e.stopHelpers(ctx, ctrs)
		e.stopAll(ctx, onlyNodes(ctrs))
	}
	var errs []error
	for _, c := range ctrs {
		what := "node " + c.Labels[labels.Node]
		if !labels.IsNode(c.Labels) {
			what = "helper " + strings.TrimPrefix(containerName(c), "/")
		}
		_, err := e.forID(c.ID).ContainerRemove(ctx, c.ID, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
		if err != nil && !cerrdefs.IsNotFound(err) {
			errs = append(errs, fmt.Errorf("remove %s: %w", what, err))
			continue
		}
		if labels.IsNode(c.Labels) {
			e.logf("✓ removed %s\n", what)
		}
	}
	for _, hc := range e.clients() {
		removed, err := network.Remove(ctx, hc.d, env)
		if err != nil {
			errs = append(errs, fmt.Errorf("host %s: %w", hc.name, err))
		} else if removed {
			e.logf("✓ removed network %s%s\n", network.Name(env), onHost(hc.name))
		}
	}

	vols, err := e.volumes(ctx, env)
	switch {
	case err != nil:
		errs = append(errs, err)
	case opts.RemoveVolumes:
		errs = append(errs, e.removeVolumes(ctx, vols))
	case len(vols) > 0:
		e.logf("  kept %d volume(s) with their data: %v (add --volumes to delete them)\n", len(vols), volumeNames(vols))
	}
	return errors.Join(errs...)
}

// stopAll stops the running containers in reverse dependency order: a node
// stops only after every node that depends on it, so a consumer can still
// reach its broker or database while it shuts down (commit offsets, leave its
// consumer group). Nodes within a wave stop in parallel. Errors are ignored:
// the forced removal that follows takes care of containers that didn't stop.
func (e *Executor) stopAll(ctx context.Context, ctrs []container.Summary) {
	byNode := make(map[string]container.Summary, len(ctrs))
	for _, c := range ctrs {
		if c.State == container.StateRunning {
			byNode[c.Labels[labels.Node]] = c
		}
	}
	for _, wave := range stopWaves(ctrs) {
		var wg sync.WaitGroup
		for _, node := range wave {
			c, ok := byNode[node]
			if !ok {
				continue
			}
			wg.Go(func() {
				start := time.Now()
				if _, err := e.forID(c.ID).ContainerStop(ctx, c.ID, client.ContainerStopOptions{}); err == nil {
					e.logf("✓ stopped node %s (%s)\n", node, time.Since(start).Round(100*time.Millisecond))
				}
			})
		}
		wg.Wait()
	}
}

// stopHelpers stops the running helper containers (chaos faults) in parallel.
func (e *Executor) stopHelpers(ctx context.Context, ctrs []container.Summary) {
	var wg sync.WaitGroup
	for _, c := range ctrs {
		if labels.IsNode(c.Labels) || c.State != container.StateRunning {
			continue
		}
		wg.Go(func() {
			if _, err := e.forID(c.ID).ContainerStop(ctx, c.ID, client.ContainerStopOptions{}); err == nil && c.Labels[labels.Chaos] != "" {
				e.logf("✓ reverted chaos %s on %s\n", c.Labels[labels.Chaos], c.Labels[labels.ChaosTarget])
			}
		})
	}
	wg.Wait()
}

func containerName(c container.Summary) string {
	if len(c.Names) > 0 {
		return c.Names[0]
	}
	return c.ID
}

// stopWaves rebuilds the dependency graph from the containers' labels and
// returns the start waves reversed. Containers created by an envforge without
// the depends-on label all stop together.
func stopWaves(ctrs []container.Summary) [][]string {
	g := &spec.Spec{}
	present := map[string]bool{}
	for _, c := range ctrs {
		present[c.Labels[labels.Node]] = true
	}
	for _, c := range ctrs {
		n := spec.Node{Name: c.Labels[labels.Node]}
		for _, d := range strings.Split(c.Labels[labels.DependsOn], ",") {
			if present[d] { // a dependency removed by hand is simply ignored
				n.DependsOn = append(n.DependsOn, d)
			}
		}
		g.Nodes = append(g.Nodes, n)
	}
	waves, err := g.Waves()
	if err != nil { // labels edited by hand into a cycle: stop everything at once
		all := make([]string, 0, len(g.Nodes))
		for _, n := range g.Nodes {
			all = append(all, n.Name)
		}
		return [][]string{all}
	}
	slices.Reverse(waves)
	return waves
}

// containers lists all containers (running or not) of an environment,
// including helpers such as chaos faults.
func (e *Executor) containers(ctx context.Context, env string) ([]container.Summary, error) {
	return e.listAll(ctx, labels.EnvFilter(env))
}

// nodes lists the containers of an environment that are nodes.
func (e *Executor) nodes(ctx context.Context, env string) ([]container.Summary, error) {
	ctrs, err := e.containers(ctx, env)
	if err != nil {
		return nil, err
	}
	return onlyNodes(ctrs), nil
}

func onlyNodes(ctrs []container.Summary) []container.Summary {
	var out []container.Summary
	for _, c := range ctrs {
		if labels.IsNode(c.Labels) {
			out = append(out, c)
		}
	}
	return out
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
