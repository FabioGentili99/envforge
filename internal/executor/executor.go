package executor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"sort"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	dnetwork "github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/FabioGentili99/envforge/internal/host"
	"github.com/FabioGentili99/envforge/internal/labels"
	"github.com/FabioGentili99/envforge/internal/network"
	"github.com/FabioGentili99/envforge/internal/spec"
)

// ErrAlreadyExists is returned by Up when the environment already has resources.
// Environments are immutable (ADR-0006): run Down first.
var ErrAlreadyExists = errors.New("environment already exists")

// Executor applies specs to a single Docker host.
type Executor struct {
	Docker host.Docker
	// Out receives human-readable progress messages.
	Out io.Writer
	// KeepOnFailure skips the rollback when Up fails, for debugging.
	KeepOnFailure bool
}

// ContainerName returns the container name of a node, e.g. "hello-server".
func ContainerName(env, node string) string { return env + "-" + node }

// Up creates the environment: network, images, then containers in declaration order.
// If any step fails, everything created so far is removed (unless KeepOnFailure).
func (e *Executor) Up(ctx context.Context, s *spec.Spec) (err error) {
	existing, err := e.containers(ctx, s.Name)
	if err != nil {
		return err
	}
	if len(existing) > 0 {
		return fmt.Errorf("%w: %q has %d container(s), run 'envforge down' first", ErrAlreadyExists, s.Name, len(existing))
	}
	e.logf("Creating environment %q\n", s.Name)

	defer func() {
		if err == nil || e.KeepOnFailure {
			return
		}
		e.logf("✗ failed, rolling back...\n")
		// Use a fresh context: ctx may be the one that was cancelled (Ctrl+C).
		if rbErr := e.Down(context.WithoutCancel(ctx), s.Name); rbErr != nil {
			err = errors.Join(err, fmt.Errorf("rollback: %w", rbErr))
		}
	}()

	netID, err := network.Ensure(ctx, e.Docker, s.Name)
	if err != nil {
		return err
	}
	e.logf("✓ network %s\n", network.Name(s.Name))

	for _, n := range s.Nodes {
		if err := e.ensureImage(ctx, n.Image); err != nil {
			return err
		}
		id, err := e.createNode(ctx, s.Name, netID, n)
		if err != nil {
			return err
		}
		if _, err := e.Docker.ContainerStart(ctx, id, client.ContainerStartOptions{}); err != nil {
			return fmt.Errorf("start node %s: %w", n.Name, err)
		}
		e.logf("✓ node %s (%s)\n", n.Name, n.Image)
	}
	return nil
}

// Down removes every container and the network of an environment.
// It only relies on labels, so it also works without the original spec.
func (e *Executor) Down(ctx context.Context, env string) error {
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
	return errors.Join(errs...)
}

// NodeStatus is the live state of one node.
type NodeStatus struct {
	Node   string
	Image  string
	State  string // e.g. "running", "exited"
	Status string // human-readable, e.g. "Up 2 minutes"
}

// Status reports the live state of an environment's nodes, sorted by name.
func (e *Executor) Status(ctx context.Context, env string) ([]NodeStatus, error) {
	ctrs, err := e.containers(ctx, env)
	if err != nil {
		return nil, err
	}
	out := make([]NodeStatus, 0, len(ctrs))
	for _, c := range ctrs {
		out = append(out, NodeStatus{
			Node:   c.Labels[labels.Node],
			Image:  c.Image,
			State:  string(c.State),
			Status: c.Status,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Node < out[j].Node })
	return out, nil
}

func (e *Executor) containers(ctx context.Context, env string) ([]container.Summary, error) {
	res, err := e.Docker.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: labels.EnvFilter(env)})
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}
	return res.Items, nil
}

// ensureImage pulls the image unless it is already present locally.
func (e *Executor) ensureImage(ctx context.Context, ref string) error {
	_, err := e.Docker.ImageInspect(ctx, ref)
	if err == nil {
		return nil
	}
	if !cerrdefs.IsNotFound(err) {
		return fmt.Errorf("inspect image %s: %w", ref, err)
	}
	e.logf("… pulling %s\n", ref)
	resp, err := e.Docker.ImagePull(ctx, ref, client.ImagePullOptions{})
	if err != nil {
		return fmt.Errorf("pull image %s: %w", ref, err)
	}
	defer resp.Close()
	if err := resp.Wait(ctx); err != nil {
		return fmt.Errorf("pull image %s: %w", ref, err)
	}
	return nil
}

// createNode creates (but does not start) the container for a node.
func (e *Executor) createNode(ctx context.Context, env, netID string, n spec.Node) (string, error) {
	mem, err := spec.ParseMemory(n.Resources.Memory) // already validated
	if err != nil {
		return "", err
	}
	netName := network.Name(env)
	res, err := e.Docker.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name: ContainerName(env, n.Name),
		Config: &container.Config{
			Image:    n.Image,
			Cmd:      n.Command,
			Env:      envList(n.Env),
			Hostname: n.Name,
			Labels:   labels.ForNode(env, n.Name),
		},
		HostConfig: &container.HostConfig{
			Resources: container.Resources{
				NanoCPUs: int64(n.Resources.CPUs * 1e9),
				Memory:   mem,
			},
		},
		NetworkingConfig: &dnetwork.NetworkingConfig{
			EndpointsConfig: map[string]*dnetwork.EndpointSettings{
				// The alias is what makes "server" resolvable from other nodes.
				netName: {NetworkID: netID, Aliases: []string{n.Name}},
			},
		},
	})
	if err != nil {
		return "", fmt.Errorf("create node %s: %w", n.Name, err)
	}
	return res.ID, nil
}

// envList converts a map to Docker's KEY=VALUE list, sorted for reproducibility.
func envList(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		out = append(out, k+"="+m[k])
	}
	return out
}

func (e *Executor) logf(format string, args ...any) {
	if e.Out != nil {
		fmt.Fprintf(e.Out, format, args...)
	}
}
