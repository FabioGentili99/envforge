package spec

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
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

	hostPorts := make(map[string]string) // "local 8080/tcp" -> node that publishes it
	for i, n := range s.Nodes {
		where := nodeRef(i, n)
		sources := 0
		for _, set := range []bool{n.Image != "", n.Service != "", n.Build != nil} {
			if set {
				sources++
			}
		}
		switch {
		case sources == 0:
			v.add("%s: one of image, service or build is required", where)
		case sources > 1:
			v.add("%s: image, service and build are mutually exclusive", where)
		case n.Service == "" && (n.Version != "" || len(n.Params) > 0):
			v.add("%s: version and params require a service", where)
		}
		v.build(where, n.Build)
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
		v.metrics(where, n.Metrics)
		if n.Host != "" && !hostNamePattern.MatchString(n.Host) {
			v.add("%s: host %q: use the name of a registered host (lowercase letters, digits, dashes) or local", where, n.Host)
		}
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
		// Ports are per host: the same port can be published on two different hosts.
		key := fmt.Sprintf("%s %d/%s", n.HostName(), p.HostPort, p.Protocol)
		if other, ok := seen[key]; ok {
			v.add("%s: ports: host port %d/%s is already published on host %s by node %s", where, p.HostPort, p.Protocol, n.HostName(), other)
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

func (v *validator) build(where string, b *Build) {
	if b == nil {
		return
	}
	switch {
	case (b.Git == "") == (b.Path == ""):
		v.add("%s: build: exactly one of git or path is required", where)
	case b.Git != "" && !strings.HasPrefix(b.Git, "https://"):
		v.add("%s: build.git: %q must be an https:// URL (public repositories only)", where, b.Git)
	case b.Path != "" && b.Ref != "":
		v.add("%s: build.ref only applies to git builds", where)
	}
	for _, f := range [][2]string{{"dir", b.Dir}, {"dockerfile", b.Dockerfile}} {
		field, p := f[0], f[1]
		if p == "" {
			continue
		}
		clean := path.Clean(strings.ReplaceAll(p, `\`, "/"))
		if path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") || hasDriveLetter(p) {
			v.add("%s: build.%s: %q must be a relative path inside the build context", where, field, p)
		}
	}
	if strings.ContainsAny(b.Ref, " #:") {
		v.add("%s: build.ref: %q contains invalid characters", where, b.Ref)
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

func (v *validator) metrics(where string, m *Metrics) {
	if m == nil {
		return
	}
	if m.Port < 1 || m.Port > 65535 {
		v.add("%s: metrics.port must be between 1 and 65535, got %d", where, m.Port)
	}
	if m.Path != "" && !strings.HasPrefix(m.Path, "/") {
		v.add("%s: metrics.path %q must start with /", where, m.Path)
	}
}

// hostNamePattern matches host names (see host.Registry); "local" matches too.
var hostNamePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$`)

func nodeRef(i int, n Node) string {
	if n.Name != "" {
		return fmt.Sprintf("nodes[%d] (%s)", i, n.Name)
	}
	return fmt.Sprintf("nodes[%d]", i)
}
