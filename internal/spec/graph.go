package spec

import (
	"fmt"
	"slices"
	"strings"
)

// Waves groups nodes into dependency levels: wave 0 has no dependencies, and
// every node in wave N depends only on nodes in earlier waves. Nodes within a
// wave keep their declaration order. Returns an error describing a cycle if
// the graph has one.
//
// This is Kahn's topological sort, computed level by level.
func (s *Spec) Waves() ([][]string, error) {
	remaining := make(map[string]int, len(s.Nodes)) // node -> unresolved dependency count
	dependents := make(map[string][]string)         // node -> nodes that depend on it
	for _, n := range s.Nodes {
		remaining[n.Name] = 0
	}
	for _, n := range s.Nodes {
		for _, d := range n.DependsOn {
			if _, ok := remaining[d]; !ok {
				return nil, fmt.Errorf("node %s depends on unknown node %q", n.Name, d)
			}
			remaining[n.Name]++
			dependents[d] = append(dependents[d], n.Name)
		}
	}

	var waves [][]string
	placed := 0
	for placed < len(s.Nodes) {
		var wave []string
		for _, n := range s.Nodes { // iterate in declaration order for stable output
			if c, ok := remaining[n.Name]; ok && c == 0 {
				wave = append(wave, n.Name)
			}
		}
		if len(wave) == 0 {
			return nil, fmt.Errorf("dependency cycle: %s", s.findCycle(remaining))
		}
		for _, name := range wave {
			delete(remaining, name)
			for _, dep := range dependents[name] {
				remaining[dep]--
			}
		}
		placed += len(wave)
		waves = append(waves, wave)
	}
	return waves, nil
}

// findCycle walks dependsOn edges among the unresolved nodes until a node
// repeats, and returns the cycle as "a -> b -> a".
func (s *Spec) findCycle(unresolved map[string]int) string {
	deps := make(map[string][]string, len(s.Nodes))
	var start string
	for _, n := range s.Nodes {
		if _, ok := unresolved[n.Name]; ok {
			deps[n.Name] = n.DependsOn
			if start == "" {
				start = n.Name
			}
		}
	}
	var path []string
	for cur := start; ; {
		if i := slices.Index(path, cur); i >= 0 {
			return strings.Join(append(path[i:], cur), " -> ")
		}
		path = append(path, cur)
		for _, d := range deps[cur] {
			if _, ok := unresolved[d]; ok {
				cur = d
				break
			}
		}
	}
}
