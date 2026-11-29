package executor

import (
	"context"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/moby/moby/api/types/container"
	dnetwork "github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/FabioGentili99/envforge/internal/labels"
	"github.com/FabioGentili99/envforge/internal/network"
	"github.com/FabioGentili99/envforge/internal/spec"
)

// createNode creates (but does not start) the container for a node.
func (e *Executor) createNode(ctx context.Context, s *spec.Spec, netID string, n spec.Node) (string, error) {
	env := s.Name
	mem, err := spec.ParseMemory(n.Resources.Memory) // already validated
	if err != nil {
		return "", err
	}
	exposed, bindings, err := portConfig(n.Ports)
	if err != nil {
		return "", err
	}
	vms, err := s.Mounts(n)
	if err != nil {
		return "", err
	}
	d, err := e.client(n.HostName())
	if err != nil {
		return "", err
	}
	vars := n.Env
	var extraHosts []string
	if multiHost(s) {
		// Port-routed networking (ADR-0009): names of nodes on other hosts resolve
		// to those hosts, and a node learns where it is reachable from elsewhere.
		if extraHosts, err = e.extraHosts(s, n); err != nil {
			return "", err
		}
		vars = maps.Clone(n.Env)
		if vars == nil {
			vars = map[string]string{}
		}
		vars["ENVFORGE_NODE_NAME"] = n.Name
		vars["ENVFORGE_HOST"] = n.HostName()
		vars["ENVFORGE_HOST_IP"] = e.Addresses[n.HostName()]
	}

	res, err := d.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name: ContainerName(env, n.Name),
		Config: &container.Config{
			Image:        s.ImageRef(n),
			Entrypoint:   n.Entrypoint,
			Cmd:          n.Command,
			Env:          envList(vars),
			Hostname:     n.Name,
			Labels:       nodeLabels(env, n),
			ExposedPorts: exposed,
			Healthcheck:  healthConfig(n.Healthcheck),
		},
		HostConfig: &container.HostConfig{
			ExtraHosts:   extraHosts,
			PortBindings: bindings,
			Mounts:       mounts(env, vms),
			Resources: container.Resources{
				NanoCPUs: int64(n.Resources.CPUs * 1e9),
				Memory:   mem,
			},
		},
		NetworkingConfig: &dnetwork.NetworkingConfig{
			EndpointsConfig: map[string]*dnetwork.EndpointSettings{
				// The alias is what makes the node resolvable by name from other nodes.
				network.Name(env): {NetworkID: netID, Aliases: []string{n.Name}},
			},
		},
	})
	if err != nil {
		return "", fmt.Errorf("create node %s%s: %w", n.Name, onHost(n.HostName()), err)
	}
	e.remember(res.ID, d)
	return res.ID, nil
}

// nodeLabels returns the container labels of a node, including its
// dependencies so that Down can stop nodes in reverse dependency order.
func nodeLabels(env string, n spec.Node) map[string]string {
	l := labels.ForNode(env, n.Name)
	l[labels.Host] = n.HostName()
	if len(n.DependsOn) > 0 {
		l[labels.DependsOn] = strings.Join(n.DependsOn, ",")
	}
	if m := n.Metrics; m != nil {
		l[labels.MetricsPort] = strconv.Itoa(m.Port)
		l[labels.MetricsPath] = m.PathOrDefault()
	}
	return l
}

// healthConfig translates the spec healthcheck into Docker's HEALTHCHECK.
// nil keeps the image's own HEALTHCHECK, if any.
func healthConfig(h *spec.Healthcheck) *container.HealthConfig {
	if h == nil {
		return nil
	}
	d := h.WithDefaults()
	return &container.HealthConfig{
		Test:        []string{"CMD-SHELL", d.Cmd},
		Interval:    d.Interval,
		Timeout:     d.Timeout,
		Retries:     d.Retries,
		StartPeriod: d.StartPeriod,
	}
}

// portConfig translates spec ports into Docker's exposed ports and host bindings.
func portConfig(ports []string) (dnetwork.PortSet, dnetwork.PortMap, error) {
	if len(ports) == 0 {
		return nil, nil, nil
	}
	exposed := dnetwork.PortSet{}
	bindings := dnetwork.PortMap{}
	for _, raw := range ports {
		p, err := spec.ParsePort(raw) // already validated
		if err != nil {
			return nil, nil, err
		}
		port, err := dnetwork.ParsePort(fmt.Sprintf("%d/%s", p.ContainerPort, p.Protocol))
		if err != nil {
			return nil, nil, err
		}
		var ip netip.Addr
		if p.HostIP != "" {
			ip = netip.MustParseAddr(p.HostIP)
		}
		exposed[port] = struct{}{}
		bindings[port] = append(bindings[port], dnetwork.PortBinding{HostIP: ip, HostPort: strconv.Itoa(int(p.HostPort))})
	}
	return exposed, bindings, nil
}

// envList converts a map to Docker's KEY=VALUE list, sorted for reproducibility.
func envList(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		out = append(out, k+"="+m[k])
	}
	return out
}
