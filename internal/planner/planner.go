package planner

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/FabioGentili99/envforge/internal/network"
	"github.com/FabioGentili99/envforge/internal/spec"
)

// Plan describes what `envforge up` will do, in order.
type Plan struct {
	Env     string
	Images  []string   // unique images to make available, sorted
	Network string     // network to create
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
		if !slices.Contains(p.Images, n.Image) {
			p.Images = append(p.Images, n.Image)
		}
	}
	slices.Sort(p.Images)
	return p, nil
}

// Render prints the plan in a human-readable form.
func (p *Plan) Render(w io.Writer) {
	fmt.Fprintf(w, "Plan for environment %q:\n\n", p.Env)
	fmt.Fprintf(w, "  1. Make images available (pulled in parallel if missing):\n")
	for _, img := range p.Images {
		fmt.Fprintf(w, "       - %s\n", img)
	}
	fmt.Fprintf(w, "  2. Create network %s\n", p.Network)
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
	if len(n.DependsOn) > 0 {
		parts = append(parts, "after "+strings.Join(n.DependsOn, ", "))
	}
	if n.Healthcheck != nil {
		parts = append(parts, "waits until healthy")
	}
	if len(n.Ports) > 0 {
		parts = append(parts, "ports "+strings.Join(n.Ports, ", "))
	}
	if len(parts) == 0 {
		return ""
	}
	return "  (" + strings.Join(parts, "; ") + ")"
}
