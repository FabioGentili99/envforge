package spec

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
)

// dnsLabel matches an RFC 1123 label: lowercase alphanumerics and '-', max 63 chars.
// Environment and node names become DNS names and container names, so they must fit.
var dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Validate checks the spec for semantic errors and reports all of them at once.
func (s *Spec) Validate() error {
	v := &validator{}

	if s.APIVersion != APIVersion {
		v.add("apiVersion: must be %q, got %q", APIVersion, s.APIVersion)
	}
	if !dnsLabel.MatchString(s.Name) {
		v.add("name: %q must be a lowercase DNS label (a-z, 0-9, '-', max 63 chars)", s.Name)
	}
	if len(s.Nodes) == 0 {
		v.add("nodes: at least one node is required")
	}

	names := make(map[string]bool, len(s.Nodes))
	for i, n := range s.Nodes {
		where := nodeRef(i, n)
		switch {
		case !dnsLabel.MatchString(n.Name):
			v.add("%s: name %q must be a lowercase DNS label", where, n.Name)
		case names[n.Name]:
			v.add("%s: duplicate node name", where)
			v.depErrors = true // the dependency graph is ambiguous
		}
		names[n.Name] = true
	}

	hostPorts := make(map[string]string) // "8080/tcp" -> node that publishes it
	for i, n := range s.Nodes {
		where := nodeRef(i, n)
		switch {
		case n.Image == "" && n.Service == "":
			v.add("%s: one of image or service is required", where)
		case n.Image != "" && n.Service != "":
			v.add("%s: image and service are mutually exclusive", where)
		case n.Service == "" && (n.Version != "" || len(n.Params) > 0):
			v.add("%s: version and params require a service", where)
		}
		if n.Resources.CPUs < 0 {
			v.add("%s: resources.cpus must be >= 0", where)
		}
		if _, err := ParseMemory(n.Resources.Memory); err != nil {
			v.add("%s: resources.memory: %v", where, err)
		}
		v.dependsOn(where, n, names)
		v.ports(where, n, hostPorts)
		v.volumes(where, n, s.Dir)
		v.healthcheck(where, n.Healthcheck)
	}

	// Cycles can only be detected reliably once every reference is known to be valid.
	if !v.depErrors {
		if _, err := s.Waves(); err != nil {
			v.add("dependsOn: %v", err)
		}
	}
	return errors.Join(v.errs...)
}

type validator struct {
	errs      []error
	depErrors bool
}

func (v *validator) add(format string, args ...any) {
	v.errs = append(v.errs, fmt.Errorf(format, args...))
}

func (v *validator) dependsOn(where string, n Node, names map[string]bool) {
	for j, d := range n.DependsOn {
		switch {
		case d == n.Name:
			v.add("%s: dependsOn: a node cannot depend on itself", where)
		case !names[d]:
			v.add("%s: dependsOn: unknown node %q", where, d)
		case slices.Index(n.DependsOn, d) != j:
			v.add("%s: dependsOn: %q listed twice", where, d)
		default:
			continue
		}
		v.depErrors = true
	}
}

func (v *validator) ports(where string, n Node, seen map[string]string) {
	for _, raw := range n.Ports {
		p, err := ParsePort(raw)
		if err != nil {
			v.add("%s: ports: %v", where, err)
			continue
		}
		key := fmt.Sprintf("%d/%s", p.HostPort, p.Protocol)
		if other, ok := seen[key]; ok {
			v.add("%s: ports: host port %s is already published by node %s", where, key, other)
			continue
		}
		seen[key] = n.Name
	}
}

func (v *validator) volumes(where string, n Node, dir string) {
	targets := map[string]bool{}
	for _, raw := range n.Volumes {
		m, err := ParseVolume(raw, dir)
		if err != nil {
			v.add("%s: volumes: %v", where, err)
			continue
		}
		if targets[m.Target] {
			v.add("%s: volumes: %s is mounted twice", where, m.Target)
		}
		targets[m.Target] = true
	}
}

func (v *validator) healthcheck(where string, h *Healthcheck) {
	if h == nil {
		return
	}
	if h.Cmd == "" {
		v.add("%s: healthcheck.cmd is required", where)
	}
	if h.Interval < 0 || h.Timeout < 0 || h.StartPeriod < 0 || h.Retries < 0 {
		v.add("%s: healthcheck: durations and retries must not be negative", where)
	}
}

func nodeRef(i int, n Node) string {
	if n.Name != "" {
		return fmt.Sprintf("nodes[%d] (%s)", i, n.Name)
	}
	return fmt.Sprintf("nodes[%d]", i)
}
