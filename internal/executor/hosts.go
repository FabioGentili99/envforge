package executor

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/FabioGentili99/envforge/internal/host"
	"github.com/FabioGentili99/envforge/internal/labels"
	"github.com/FabioGentili99/envforge/internal/spec"
)

// Multi-host support (ADR-0039). Executor.Docker is the local daemon;
// Executor.Remote holds a client per remote host the environment uses, and
// every container carries an envforge.host label, so operations on existing
// containers are routed to the right daemon from labels alone.

// hostClient is a host name with its Docker client.
type hostClient struct {
	name string
	d    host.Docker
}

// clients returns the local client and every remote one, local first.
func (e *Executor) clients() []hostClient {
	out := []hostClient{{spec.LocalHost, e.Docker}}
	names := make([]string, 0, len(e.Remote))
	for name := range e.Remote {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		out = append(out, hostClient{name, e.Remote[name]})
	}
	return out
}

// client returns the Docker client of a host.
func (e *Executor) client(hostName string) (host.Docker, error) {
	if hostName == "" || hostName == spec.LocalHost {
		return e.Docker, nil
	}
	if d, ok := e.Remote[hostName]; ok {
		return d, nil
	}
	return nil, fmt.Errorf("not connected to host %s", hostName)
}

// remember records which daemon a container lives on.
func (e *Executor) remember(id string, d host.Docker) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.byID == nil {
		e.byID = map[string]host.Docker{}
	}
	e.byID[id] = d
}

// forID returns the daemon of a container seen by containers() or created by Up.
func (e *Executor) forID(id string) host.Docker {
	e.mu.Lock()
	defer e.mu.Unlock()
	if d, ok := e.byID[id]; ok {
		return d
	}
	return e.Docker
}

// listAll lists matching containers on every host, remembering where each lives.
func (e *Executor) listAll(ctx context.Context, f client.Filters) ([]container.Summary, error) {
	var out []container.Summary
	var errs []error
	for _, hc := range e.clients() {
		res, err := hc.d.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: f})
		if err != nil {
			errs = append(errs, fmt.Errorf("list containers on %s: %w", hc.name, err))
			continue
		}
		for _, c := range res.Items {
			e.remember(c.ID, hc.d)
			out = append(out, c)
		}
	}
	return out, errors.Join(errs...)
}

// hostsOf returns the hosts the spec's nodes run on, local first.
func hostsOf(s *spec.Spec) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, n := range s.Nodes {
		if h := n.HostName(); !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i] == spec.LocalHost || (out[j] != spec.LocalHost && out[i] < out[j])
	})
	return out
}

// multiHost reports whether the spec spans more than one host.
func multiHost(s *spec.Spec) bool { return len(hostsOf(s)) > 1 }

// extraHosts maps every node on another host to that host's address
// (port-routed networking, ADR-0009): "kafka:9092" then reaches the host
// where kafka publishes 9092. Nodes on the same host resolve each other
// through Docker's DNS on their bridge network, as on a single host.
func (e *Executor) extraHosts(s *spec.Spec, n spec.Node) ([]string, error) {
	var out []string
	for _, m := range s.Nodes {
		if m.HostName() == n.HostName() {
			continue
		}
		addr, ok := e.Addresses[m.HostName()]
		if !ok || addr == "" {
			return nil, fmt.Errorf("node %s on %s needs the address of host %s, where %s runs", n.Name, n.HostName(), m.HostName(), m.Name)
		}
		out = append(out, m.Name+":"+addr)
	}
	sort.Strings(out)
	return out, nil
}

// checkRemote rejects what remote hosts can't do yet.
func (e *Executor) checkRemote(s *spec.Spec) error {
	var errs []error
	for _, n := range s.Nodes {
		if !n.Remote() {
			continue
		}
		if _, err := e.client(n.Host); err != nil {
			errs = append(errs, fmt.Errorf("node %s: %w", n.Name, err))
		}
		if n.Build != nil {
			errs = append(errs, fmt.Errorf("node %s: building images for remote hosts is not supported yet (Phase 4: images); use an image", n.Name))
		}
	}
	return errors.Join(errs...)
}

// onHost returns " on <host>" for remote hosts, for progress messages.
func onHost(h string) string {
	if h == "" || h == spec.LocalHost {
		return ""
	}
	return " on " + h
}

// hostLabel returns the host of a container, "local" when unlabelled.
func hostLabel(c container.Summary) string {
	if h := c.Labels[labels.Host]; h != "" {
		return h
	}
	return spec.LocalHost
}
