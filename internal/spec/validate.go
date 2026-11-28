package spec

import (
	"errors"
	"fmt"
	"regexp"
)

// dnsLabel matches an RFC 1123 label: lowercase alphanumerics and '-', max 63 chars.
// Environment and node names become DNS names and container names, so they must fit.
var dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Validate checks the spec for semantic errors and reports all of them at once.
func (s *Spec) Validate() error {
	var errs []error
	add := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	if s.APIVersion != APIVersion {
		add("apiVersion: must be %q, got %q", APIVersion, s.APIVersion)
	}
	if !dnsLabel.MatchString(s.Name) {
		add("name: %q must be a lowercase DNS label (a-z, 0-9, '-', max 63 chars)", s.Name)
	}
	if len(s.Nodes) == 0 {
		add("nodes: at least one node is required")
	}

	seen := make(map[string]bool, len(s.Nodes))
	for i, n := range s.Nodes {
		where := fmt.Sprintf("nodes[%d]", i)
		if n.Name != "" {
			where = fmt.Sprintf("nodes[%d] (%s)", i, n.Name)
		}
		switch {
		case !dnsLabel.MatchString(n.Name):
			add("%s: name %q must be a lowercase DNS label", where, n.Name)
		case seen[n.Name]:
			add("%s: duplicate node name", where)
		}
		seen[n.Name] = true

		if n.Image == "" {
			add("%s: image is required", where)
		}
		if n.Resources.CPUs < 0 {
			add("%s: resources.cpus must be >= 0", where)
		}
		if _, err := ParseMemory(n.Resources.Memory); err != nil {
			add("%s: resources.memory: %v", where, err)
		}
	}
	return errors.Join(errs...)
}
