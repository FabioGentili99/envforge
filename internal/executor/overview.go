package executor

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"

	"github.com/FabioGentili99/envforge/internal/labels"
)

// Live is what Docker currently holds for one environment, found through labels.
type Live struct {
	Env        string
	Nodes      []NodeState // sorted by node name
	Networks   []string    // network IDs
	Volumes    []string    // volume names, sorted
	Images     []image.Summary
	ImageBytes int64
}

// NodeState is a node's container state.
type NodeState struct {
	Node  string
	ID    string
	State container.ContainerState
}

// Running returns how many nodes are running.
func (l *Live) Running() int {
	n := 0
	for _, s := range l.Nodes {
		if s.State == container.StateRunning {
			n++
		}
	}
	return n
}

// NotRunning returns the nodes that exist but aren't running, as "name (state)".
func (l *Live) NotRunning() []string {
	var out []string
	for _, s := range l.Nodes {
		if s.State != container.StateRunning {
			out = append(out, fmt.Sprintf("%s (%s)", s.Node, s.State))
		}
	}
	return out
}

// Missing returns the expected nodes that have no container at all.
func (l *Live) Missing(expected []string) []string {
	var out []string
	for _, name := range expected {
		if strings.Contains(name, "@") {
			continue // a node on a remote host ("sensor@pi1"): not visible from here
		}
		if !slices.ContainsFunc(l.Nodes, func(s NodeState) bool { return s.Node == name }) {
			out = append(out, name)
		}
	}
	return out
}

// Overview groups every envforge-managed container, network, volume and
// built image by environment. It needs no state: labels are the ground truth.
func (e *Executor) Overview(ctx context.Context) (map[string]*Live, error) {
	out := map[string]*Live{}
	get := func(env string) *Live {
		if out[env] == nil {
			out[env] = &Live{Env: env}
		}
		return out[env]
	}
	f := labels.ManagedFilter()

	ctrs, err := e.Docker.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: f})
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}
	for _, c := range ctrs.Items {
		if !labels.IsNode(c.Labels) {
			continue // helpers (chaos faults) are not nodes
		}
		l := get(c.Labels[labels.Env])
		l.Nodes = append(l.Nodes, NodeState{Node: c.Labels[labels.Node], ID: c.ID, State: c.State})
	}

	nets, err := e.Docker.NetworkList(ctx, client.NetworkListOptions{Filters: f})
	if err != nil {
		return nil, fmt.Errorf("list networks: %w", err)
	}
	for _, n := range nets.Items {
		l := get(n.Labels[labels.Env])
		l.Networks = append(l.Networks, n.ID)
	}

	vols, err := e.Docker.VolumeList(ctx, client.VolumeListOptions{Filters: f})
	if err != nil {
		return nil, fmt.Errorf("list volumes: %w", err)
	}
	for _, v := range vols.Items {
		l := get(v.Labels[labels.Env])
		l.Volumes = append(l.Volumes, v.Name)
	}

	imgs, err := e.Docker.ImageList(ctx, client.ImageListOptions{Filters: f})
	if err != nil {
		return nil, fmt.Errorf("list images: %w", err)
	}
	for _, img := range imgs.Items {
		l := get(img.Labels[labels.Env])
		l.Images = append(l.Images, img)
		l.ImageBytes += img.Size
	}

	for _, l := range out {
		slices.SortFunc(l.Nodes, func(a, b NodeState) int { return cmp.Compare(a.Node, b.Node) })
		slices.Sort(l.Volumes)
	}
	return out, nil
}
