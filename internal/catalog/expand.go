package catalog

import (
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/FabioGentili99/envforge/internal/spec"
)

// Expand replaces every node that uses `service:` with the template's node,
// merged with the fields set by the user (ADR-0024). Nodes using `image:`
// are left untouched. The caller should validate the spec again afterwards,
// since templates contribute health checks and volumes.
func (c *Catalog) Expand(s *spec.Spec) error {
	var errs []error
	out := make([]spec.Node, 0, len(s.Nodes))
	for _, n := range s.Nodes {
		if n.Service == "" {
			out = append(out, n)
			continue
		}
		expanded, err := c.expandNode(n)
		if err != nil {
			errs = append(errs, fmt.Errorf("node %s: %w", n.Name, err))
			out = append(out, n)
			continue
		}
		out = append(out, expanded...)
	}
	s.Nodes = out
	return errors.Join(errs...)
}

// expandNode returns the expanded node, followed by its exporter node if the
// template has one and the user didn't disable it.
func (c *Catalog) expandNode(user spec.Node) ([]spec.Node, error) {
	t, err := c.Get(user.Service)
	if err != nil {
		return nil, err
	}
	vars, err := t.variables(user)
	if err != nil {
		return nil, err
	}
	lookup := func(name string) (string, bool) { v, ok := vars[name]; return v, ok }

	base := t.Node.Clone()
	if err := spec.InterpolateValue(&base, "template "+t.Name, lookup); err != nil {
		return nil, err
	}
	out := merge(base, user)
	out.Origin = t.Name + " " + vars["version"]
	if err := t.checkMemory(out); err != nil {
		return nil, err
	}
	nodes := []spec.Node{out}

	if t.Exporter != nil {
		switch vars[ExporterParam] {
		case "true":
			exp := t.Exporter.Clone()
			if err := spec.InterpolateValue(&exp, "template "+t.Name+" exporter", lookup); err != nil {
				return nil, err
			}
			exp.Name = user.Name + "-exporter"
			exp.DependsOn = []string{user.Name}
			exp.Origin = t.Name + " exporter"
			exp.Host = user.Host // next to the service it scrapes
			nodes = append(nodes, exp)
		case "false":
		default:
			return nil, fmt.Errorf("param %s must be \"true\" or \"false\", got %q", ExporterParam, vars[ExporterParam])
		}
	}
	return nodes, nil
}

// variables returns the values available to the template: version, node and params.
func (t *Template) variables(user spec.Node) (map[string]string, error) {
	vars := map[string]string{"version": t.DefaultVersion, "node": user.Name}
	if user.Version != "" {
		vars["version"] = user.Version
	}
	var errs []string
	for name := range user.Params {
		if _, ok := t.Params[name]; !ok {
			errs = append(errs, fmt.Sprintf("unknown param %q for service %s (params: %s)", name, t.Name, strings.Join(t.ParamNames(), ", ")))
		}
	}
	for _, name := range t.ParamNames() {
		p := t.Params[name]
		v, ok := user.Params[name]
		switch {
		case ok:
			vars[name] = v
		case p.Required:
			errs = append(errs, fmt.Sprintf("param %q is required by service %s", name, t.Name))
		default:
			vars[name] = p.Default
		}
	}
	if len(errs) > 0 {
		return nil, errors.New(strings.Join(errs, "; "))
	}
	return vars, nil
}

// checkMemory rejects a memory limit below the template's minimum.
func (t *Template) checkMemory(n spec.Node) error {
	minMem, _ := spec.ParseMemory(t.MinMemory)
	got, err := spec.ParseMemory(n.Resources.Memory)
	if err != nil || minMem == 0 || got == 0 {
		return err
	}
	if got < minMem {
		return fmt.Errorf("resources.memory %s is below the minimum for %s (%s)", n.Resources.Memory, t.Name, t.MinMemory)
	}
	return nil
}

// merge lays the user's node over the template's: user values win.
func merge(base, user spec.Node) spec.Node {
	out := base
	out.Name = user.Name
	// The node is now a plain image node: service/version/params have been consumed.
	out.Service, out.Version, out.Params = "", "", nil
	out.DependsOn = user.DependsOn
	out.Ports = user.Ports
	out.Host = user.Host

	if len(user.Command) > 0 {
		out.Command = user.Command
	}
	if len(user.Entrypoint) > 0 {
		out.Entrypoint = user.Entrypoint
	}
	if user.Healthcheck != nil {
		out.Healthcheck = user.Healthcheck
	}
	if user.Resources.CPUs > 0 {
		out.Resources.CPUs = user.Resources.CPUs
	}
	if user.Resources.Memory != "" {
		out.Resources.Memory = user.Resources.Memory
	}

	if len(user.Env) > 0 {
		out.Env = maps.Clone(base.Env)
		if out.Env == nil {
			out.Env = map[string]string{}
		}
		maps.Copy(out.Env, user.Env)
	}

	// User volumes replace template volumes mounted at the same target.
	if len(user.Volumes) > 0 {
		userTargets := map[string]bool{}
		for _, v := range user.Volumes {
			if m, err := spec.ParseVolume(v, ""); err == nil {
				userTargets[m.Target] = true
			}
		}
		out.Volumes = nil
		for _, v := range base.Volumes {
			if m, err := spec.ParseVolume(v, ""); err == nil && !userTargets[m.Target] {
				out.Volumes = append(out.Volumes, v)
			}
		}
		out.Volumes = append(out.Volumes, user.Volumes...)
	}
	return out
}
