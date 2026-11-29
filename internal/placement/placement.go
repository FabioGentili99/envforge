// Package placement checks where an environment's nodes run (ADR-0038): that
// their hosts exist, fit in memory, and that nodes reached from another host
// are reachable through port-routed networking (ADR-0009).
package placement

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/FabioGentili99/envforge/internal/host"
	"github.com/FabioGentili99/envforge/internal/spec"
)

// Check verifies the placement against the host registry, without connecting
// to any host. It reports every problem at once.
func Check(s *spec.Spec, reg *host.Registry) error {
	var errs []string
	nodes := map[string]spec.Node{}
	for _, n := range s.Nodes {
		nodes[n.Name] = n
	}
	known := append([]string{spec.LocalHost}, reg.Names()...)

	for _, n := range s.Nodes {
		if !n.Remote() {
			continue
		}
		if _, ok := reg.Get(n.Host); !ok {
			errs = append(errs, fmt.Sprintf("node %s: host %q is not registered (hosts: %s); add it with `envforge host add`",
				n.Name, n.Host, strings.Join(known, ", ")))
		}
		if n.Resources.Memory == "" {
			errs = append(errs, fmt.Sprintf("node %s: resources.memory is required on remote host %s, so its memory budget can be checked",
				n.Name, n.Host))
		}
	}

	// Port-routed networking: a node reached from another host is addressed as
	// <name>:<port>, which resolves to its host's IP. That works only if the
	// port is published on the host under the same number, on all interfaces.
	for _, n := range s.Nodes {
		for _, dep := range n.DependsOn {
			target, ok := nodes[dep]
			if !ok || target.HostName() == n.HostName() {
				continue
			}
			if p := crossHostPortProblem(target); p != "" {
				errs = append(errs, fmt.Sprintf("node %s (host %s) depends on %s (host %s), which other hosts reach as %s:<port>: %s",
					n.Name, n.HostName(), target.Name, target.HostName(), target.Name, p))
			}
		}
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "\n"))
	}
	return nil
}

func crossHostPortProblem(n spec.Node) string {
	if len(n.Ports) == 0 {
		return `publish the ports they use with the same number, e.g. ports: ["9092:9092"]`
	}
	var bad []string
	for _, raw := range n.Ports {
		p, err := spec.ParsePort(raw)
		if err != nil {
			continue // reported by spec validation
		}
		if p.HostPort != p.ContainerPort || p.HostIP == "127.0.0.1" {
			bad = append(bad, raw)
		}
	}
	if len(bad) > 0 {
		return fmt.Sprintf("ports %s must be published with the same number on all interfaces (e.g. \"%d:%d\"), or remote clients can't reach %s:<port>",
			strings.Join(bad, ", "), firstContainerPort(bad), firstContainerPort(bad), n.Name)
	}
	return ""
}

func firstContainerPort(raw []string) uint16 {
	p, _ := spec.ParsePort(raw[0])
	return p.ContainerPort
}

// RemoteHosts returns the remote hosts the spec uses, sorted.
func RemoteHosts(s *spec.Spec) []string {
	var out []string
	for _, n := range s.Nodes {
		if n.Remote() && !slices.Contains(out, n.Host) {
			out = append(out, n.Host)
		}
	}
	sort.Strings(out)
	return out
}

// Usage is the memory the nodes of one host declare.
type Usage struct {
	Host     string
	Nodes    []string
	Declared int64 // sum of resources.memory
	Capacity int64 // memory available for nodes: total minus reserve; 0 = unknown
}

// Fits reports whether the declared memory fits (true when capacity is unknown).
func (u Usage) Fits() bool { return u.Capacity == 0 || u.Declared <= u.Capacity }

// Usages sums declared memory per host; capacity maps host to available memory.
func Usages(s *spec.Spec, capacity map[string]int64) []Usage {
	byHost := map[string]*Usage{}
	var order []string
	for _, n := range s.Nodes {
		h := n.HostName()
		u := byHost[h]
		if u == nil {
			u = &Usage{Host: h, Capacity: capacity[h]}
			byHost[h] = u
			order = append(order, h)
		}
		mem, _ := spec.ParseMemory(n.Resources.Memory) // validated
		u.Declared += mem
		u.Nodes = append(u.Nodes, n.Name)
	}
	sort.SliceStable(order, func(i, j int) bool { // local first, then by name
		return order[i] == spec.LocalHost || (order[j] != spec.LocalHost && order[i] < order[j])
	})
	out := make([]Usage, len(order))
	for i, h := range order {
		out[i] = *byHost[h]
	}
	return out
}

// Budget returns an error for every remote host whose nodes don't fit.
func Budget(s *spec.Spec, capacity map[string]int64) error {
	var errs []string
	for _, u := range Usages(s, capacity) {
		if u.Host == spec.LocalHost || u.Fits() {
			continue
		}
		errs = append(errs, fmt.Sprintf("host %s: nodes %s declare %s of memory, but only %s is available for nodes (total minus the reserve); move a node to another host or lower its resources.memory",
			u.Host, strings.Join(u.Nodes, ", "), MiB(u.Declared), MiB(u.Capacity)))
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "\n"))
	}
	return nil
}

// MiB formats bytes for messages.
func MiB(b int64) string {
	if b >= 10<<30 {
		return fmt.Sprintf("%.1fGi", float64(b)/(1<<30))
	}
	return fmt.Sprintf("%dMi", b>>20)
}
