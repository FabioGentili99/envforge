package executor

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/moby/moby/api/types/container"

	"github.com/FabioGentili99/envforge/internal/labels"
)

// NodeStatus is the live state of one node.
type NodeStatus struct {
	Node string `json:"node"`
	Host string `json:"host"` // "local" or a remote host
	// DependsOn lists the node's dependencies (from its envforge.depends-on label).
	DependsOn []string `json:"dependsOn"`
	Image     string   `json:"image"`
	State     string   `json:"state"`  // e.g. "running", "exited"
	Health    string   `json:"health"` // "healthy", "unhealthy", "starting", or "" without healthcheck
	Status    string   `json:"status"` // human-readable, e.g. "Up 2 minutes"
	Ports     string   `json:"ports"`  // published ports, e.g. "15432->5432/tcp"
}

// Status reports the live state of an environment's nodes, sorted by name.
func (e *Executor) Status(ctx context.Context, env string) ([]NodeStatus, error) {
	ctrs, err := e.nodes(ctx, env)
	if err != nil {
		return nil, err
	}
	out := make([]NodeStatus, 0, len(ctrs))
	for _, c := range ctrs {
		ns := NodeStatus{
			Node:      c.Labels[labels.Node],
			Host:      hostLabel(c),
			DependsOn: splitList(c.Labels[labels.DependsOn]),
			Image:     c.Image,
			State:     string(c.State),
			Status:    c.Status,
			Ports:     formatPorts(c.Ports),
		}
		ns.Health = health(c)
		out = append(out, ns)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Node < out[j].Node })
	return out, nil
}

// health returns the health status of a listed container. Engines older than
// API 1.52 don't fill Summary.Health, so it falls back to the status text,
// e.g. "Up 3 seconds (healthy)" or "Up 1 second (health: starting)".
func health(c container.Summary) string {
	if c.Health != nil && c.Health.Status != "" && c.Health.Status != container.NoHealthcheck {
		return string(c.Health.Status)
	}
	switch {
	case strings.Contains(c.Status, "(healthy)"):
		return string(container.Healthy)
	case strings.Contains(c.Status, "(unhealthy)"):
		return string(container.Unhealthy)
	case strings.Contains(c.Status, "(health: starting)"):
		return string(container.Starting)
	}
	return ""
}

// formatPorts renders published ports, collapsing the IPv4/IPv6 duplicates Docker reports.
func formatPorts(ports []container.PortSummary) string {
	var out []string
	for _, p := range ports {
		if p.PublicPort == 0 {
			continue
		}
		s := fmt.Sprintf("%d->%d/%s", p.PublicPort, p.PrivatePort, p.Type)
		if p.IP.IsValid() && !p.IP.IsUnspecified() {
			s = p.IP.String() + ":" + s
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return strings.Join(out, ", ")
}

func splitList(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, ",")
}
