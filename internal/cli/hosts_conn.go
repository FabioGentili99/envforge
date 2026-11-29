package cli

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/FabioGentili99/envforge/internal/build"
	"github.com/FabioGentili99/envforge/internal/executor"
	"github.com/FabioGentili99/envforge/internal/host"
	"github.com/FabioGentili99/envforge/internal/placement"
	"github.com/FabioGentili99/envforge/internal/spec"
)

// remoteSuffix marks remote nodes in the state's node list: "sensor@pi1".
const remoteSuffix = "@"

// recordedNodes returns the node names to record in the state database;
// remote nodes carry their host, so `down --env` finds them without the spec.
func recordedNodes(s *spec.Spec) []string {
	names := make([]string, 0, len(s.Nodes))
	for _, n := range s.Nodes {
		if n.Remote() {
			names = append(names, n.Name+remoteSuffix+n.Host)
			continue
		}
		names = append(names, n.Name)
	}
	return names
}

// envHosts returns the remote hosts an environment uses: from the spec when it
// describes this environment, otherwise from what `up` recorded.
func envHosts(cmd *cobra.Command, opts *options, env string) []string {
	if s, err := loadSpec(opts); err == nil && s.Name == env {
		return placement.RemoteHosts(s)
	}
	st, err := openStateStrict()
	if err != nil {
		return nil
	}
	defer st.Close()
	rec, ok, err := st.Get(env)
	if err != nil || !ok {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, n := range rec.Nodes {
		if _, h, ok := strings.Cut(n, remoteSuffix); ok && !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	sort.Strings(out)
	return out
}

// withExecutor connects to the local Docker daemon and to the given remote
// hosts, and works out the addresses port-routed networking needs (ADR-0039).
func withExecutor(cmd *cobra.Command, remote []string, fn func(ex *executor.Executor) error) error {
	return withDocker(cmd.Context(), func(d host.Docker) error {
		ex := &executor.Executor{Docker: d, Out: cmd.OutOrStdout()}
		if len(remote) == 0 {
			return fn(ex)
		}
		conns, addrs, err := connectHosts(cmd.Context(), remote)
		for _, c := range conns {
			defer c.Close()
		}
		if err != nil {
			return err
		}
		reg, err := loadHosts()
		if err != nil {
			return err
		}
		ex.Remote = map[string]host.Docker{}
		ex.HostBuilders = map[string]build.Builder{}
		for name, c := range conns {
			ex.Remote[name] = c
			h, _ := reg.Get(name)
			if t, err := host.ParseTarget(c.Target); err == nil {
				// Images of nodes on this host are built on it, natively (ADR-0040).
				ex.HostBuilders[name] = build.SSH{Target: t, IdentityFile: h.IdentityFile}
			}
		}
		ex.Addresses = addrs
		return fn(ex)
	})
}

// connectHosts connects to the remote hosts in parallel. The addresses map
// holds, for every host and for "local", the IPv4 address where other hosts
// reach its published ports.
func connectHosts(ctx context.Context, names []string) (map[string]*host.Connection, map[string]string, error) {
	reg, err := loadHosts()
	if err != nil {
		return nil, nil, err
	}
	conns := map[string]*host.Connection{}
	addrs := map[string]string{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	var errs []error
	for _, name := range names {
		h, ok := reg.Get(name)
		if !ok {
			errs = append(errs, fmt.Errorf("host %s is not registered (envforge host add)", name))
			continue
		}
		wg.Go(func() {
			cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			conn, err := host.ConnectRemote(cctx, h)
			var ip string
			if err == nil {
				addr := h.Address
				if addr == "" {
					addr = conn.Address
				}
				ip, err = host.ResolveIPv4(cctx, addr)
				if err != nil {
					err = fmt.Errorf("host %s: %w (set `address:` in hosts.yaml)", name, err)
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if conn != nil {
				conns[name] = conn
			}
			if err != nil {
				errs = append(errs, err)
				return
			}
			addrs[name] = ip
		})
	}
	wg.Wait()
	if len(errs) > 0 {
		return conns, nil, errors.Join(errs...)
	}

	local := reg.LocalAddress
	if local == "" {
		// The local IP of the route to a remote host is where it reaches us.
		for _, name := range names {
			ip := addrs[name]
			if host.IsLoopback(ip) {
				continue
			}
			if l, err := host.LocalIPTowards(ip); err == nil && !host.IsLoopback(l) {
				local = l
				break
			}
		}
	}
	if local == "" {
		return conns, nil, errors.New("cannot work out where remote hosts reach this machine: set `localAddress:` in hosts.yaml (e.g. this PC's LAN IP)")
	}
	ip, err := host.ResolveIPv4(ctx, local)
	if err != nil {
		return conns, nil, fmt.Errorf("localAddress: %w", err)
	}
	addrs[spec.LocalHost] = ip
	return conns, addrs, nil
}

// remoteCount counts the recorded nodes that run on remote hosts.
func remoteCount(nodes []string) int {
	n := 0
	for _, name := range nodes {
		if strings.Contains(name, remoteSuffix) {
			n++
		}
	}
	return n
}

// remoteExec returns the ssh command that runs `docker <args>` on a host,
// through the first ssh target that answers.
func remoteExec(cmd *cobra.Command, hostName string, tty bool, dockerArgs []string) (string, []string, error) {
	reg, err := loadHosts()
	if err != nil {
		return "", nil, err
	}
	h, ok := reg.Get(hostName)
	if !ok {
		return "", nil, fmt.Errorf("host %s is not registered", hostName)
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
	defer cancel()
	conn, err := host.ConnectRemote(ctx, h)
	if err != nil {
		return "", nil, err
	}
	_ = conn.Close()
	t, err := host.ParseTarget(conn.Target)
	if err != nil {
		return "", nil, err
	}
	return "ssh", host.ExecArgs(t, h.IdentityFile, tty, append([]string{"docker"}, dockerArgs...)), nil
}
