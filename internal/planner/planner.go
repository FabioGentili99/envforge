package planner

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/FabioGentili99/envforge/internal/executor"
	"github.com/FabioGentili99/envforge/internal/network"
	"github.com/FabioGentili99/envforge/internal/spec"
)

// Plan describes what `envforge up` will do, in order.
type Plan struct {
	Env     string
	Images  []string   // unique images to pull if missing, sorted
	Builds  []string   // "node ← source" for build nodes, in declaration order
	Network string     // network to create
	Volumes []string   // named volumes (created if missing), sorted
	Waves   [][]string // node names grouped by dependency level
	nodes   map[string]spec.Node
}

// New builds the plan for a validated spec.
func New(s *spec.Spec) (*Plan, error) {
	waves, err := s.Waves()
	if err != nil {
		return nil, err
	}
	p := &Plan{Env: s.Name, Network: network.Name(s.Name), Waves: waves, nodes: map[string]spec.Node{}}
	for _, n := range s.Nodes {
		p.nodes[n.Name] = n
		switch {
		case n.Build != nil:
			p.Builds = append(p.Builds, fmt.Sprintf("%s ← %s", n.Name, executor.BuildSource(s, n)))
		case !slices.Contains(p.Images, n.Image):
			p.Images = append(p.Images, n.Image)
		}
		mounts, err := s.Mounts(n)
		if err != nil {
			return nil, err
		}
		for _, m := range mounts {
			if v := executor.VolumeName(s.Name, m.Source); m.Type == spec.MountVolume && !slices.Contains(p.Volumes, v) {
				p.Volumes = append(p.Volumes, v)
			}
		}
	}
	slices.Sort(p.Images)
	slices.Sort(p.Volumes)
	return p, nil
}

// Render prints the plan in a human-readable form.
func (p *Plan) Render(w io.Writer) {
	fmt.Fprintf(w, "Plan for environment %q:\n\n", p.Env)
	fmt.Fprintf(w, "  1. Make images available, in parallel:\n")
	for _, img := range p.Images {
		fmt.Fprintf(w, "       - pull %s (if missing)\n", img)
	}
	for _, b := range p.Builds {
		fmt.Fprintf(w, "       - build %s\n", b)
	}
	fmt.Fprintf(w, "  2. Create network %s\n", p.Network)
	if len(p.Volumes) > 0 {
		fmt.Fprintf(w, "     Create volumes if missing (existing data is kept): %s\n", strings.Join(p.Volumes, ", "))
	}
	fmt.Fprintf(w, "  3. Create %d containers\n", len(p.nodes))
	fmt.Fprintf(w, "  4. Start nodes as soon as their dependencies are ready:\n")
	for i, wave := range p.Waves {
		fmt.Fprintf(w, "       wave %d:\n", i+1)
		for _, name := range wave {
			fmt.Fprintf(w, "         - %s%s\n", name, p.describe(name))
		}
	}
}

func (p *Plan) describe(name string) string {
	n := p.nodes[name]
	var parts []string
	if n.Remote() {
		parts = append(parts, "on "+n.Host)
	}
	if n.Origin != "" {
		parts = append(parts, n.Origin)
	}
	if len(n.DependsOn) > 0 {
		parts = append(parts, "after "+strings.Join(n.DependsOn, ", "))
	}
	if n.Healthcheck != nil {
		parts = append(parts, "waits until healthy")
	}
	if len(n.Ports) > 0 {
		parts = append(parts, "ports "+strings.Join(n.Ports, ", "))
	}
	if m := n.Metrics; m != nil {
		parts = append(parts, fmt.Sprintf("metrics :%d%s", m.Port, m.PathOrDefault()))
	}
	if len(parts) == 0 {
		return ""
	}
	return "  (" + strings.Join(parts, "; ") + ")"
}
