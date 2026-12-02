package chaos

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"

	"github.com/FabioGentili99/envforge/internal/executor"
	"github.com/FabioGentili99/envforge/internal/host"
	"github.com/FabioGentili99/envforge/internal/labels"
)

// agentScript runs network faults inside the node's network namespace.
//
//go:embed agent.py
var agentScript string

// Helper images (multi-arch, so they also run on Raspberry Pi hosts).
const (
	NetImage    = "nicolaka/netshoot:v0.13" // iptables, conntrack, ss, python3
	DockerImage = "docker:27.5-cli"         // docker CLI for pause/kill timers
)

// Kinds of faults.
const (
	Latency   = "latency"
	Loss      = "loss"
	Pause     = "pause"
	Kill      = "kill"
	Partition = "partition"
	Stress    = "stress"
)

// injectTimeout bounds the wait for a helper to report that its fault is active.
const injectTimeout = 30 * time.Second

// Fault is an active (or finished) fault, read back from its helper's labels.
type Fault struct {
	Kind      string    `json:"kind"`
	Env       string    `json:"env"`
	Target    string    `json:"target"`
	Spec      string    `json:"spec"`
	Until     time.Time `json:"until"` // zero: until healed
	Running   bool      `json:"running"`
	Container string    `json:"container"`
}

// Describe returns e.g. "latency +200ms on etl/kafka".
func (f Fault) Describe() string {
	d := f.Kind
	if f.Spec != "" {
		d += " " + f.Spec
	}
	return d + " on " + f.Env + "/" + f.Target
}

// Chaos injects and heals faults on the nodes of an environment.
type Chaos struct {
	// Docker is the local daemon; Remote holds the clients of remote hosts the
	// environment uses (ADR-0039). Faults on a node run on the node's host.
	Docker host.Docker
	Remote map[string]host.Docker
	Out    io.Writer
	Now    func() time.Time // for tests; default time.Now
	// PollInterval is how often a new helper is checked (default 300ms).
	PollInterval time.Duration

	mu   sync.Mutex
	byID map[string]host.Docker // container ID -> its daemon
}

// list lists matching containers on every host, remembering their daemon.
func (c *Chaos) list(ctx context.Context, f client.Filters) (client.ContainerListResult, error) {
	out := client.ContainerListResult{}
	clients := []host.Docker{c.Docker}
	for _, name := range sortedKeys(c.Remote) {
		clients = append(clients, c.Remote[name])
	}
	for _, d := range clients {
		res, err := d.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: f})
		if err != nil {
			return out, fmt.Errorf("list containers: %w", err)
		}
		for _, ctr := range res.Items {
			c.remember(ctr.ID, d)
			out.Items = append(out.Items, ctr)
		}
	}
	return out, nil
}

func (c *Chaos) remember(id string, d host.Docker) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byID == nil {
		c.byID = map[string]host.Docker{}
	}
	c.byID[id] = d
}

// forID returns the daemon of a container listed or created by this Chaos.
func (c *Chaos) forID(id string) host.Docker {
	c.mu.Lock()
	defer c.mu.Unlock()
	if d, ok := c.byID[id]; ok {
		return d
	}
	return c.Docker
}

// hostOf returns the host label of a container ("local" when unlabelled).
func hostOf(ctr container.Summary) string {
	if h := ctr.Labels[labels.Host]; h != "" {
		return h
	}
	return "local"
}

// LatencyOptions configures a latency fault.
type LatencyOptions struct {
	Delay, Jitter time.Duration
	Ports         []int // default: every port the node listens on
	Duration      time.Duration
}

// Latency delays every TCP response of the node.
func (c *Chaos) Latency(ctx context.Context, env, node string, o LatencyOptions) (Fault, error) {
	if o.Delay <= 0 {
		return Fault{}, errors.New("latency must be positive, e.g. 200ms")
	}
	if o.Jitter < 0 || o.Jitter > o.Delay {
		return Fault{}, errors.New("jitter must be between 0 and the latency")
	}
	spec := "+" + o.Delay.String()
	if o.Jitter > 0 {
		spec += " ±" + o.Jitter.String()
	}
	ports := make([]string, len(o.Ports))
	for i, p := range o.Ports {
		ports[i] = strconv.Itoa(p)
	}
	return c.inject(ctx, env, node, Latency, spec, o.Duration, func(target container.Summary) client.ContainerCreateOptions {
		return c.netHelper(env, node, target, Latency, map[string]string{
			"CHAOS_DELAY_MS":  strconv.FormatInt(o.Delay.Milliseconds(), 10),
			"CHAOS_JITTER_MS": strconv.FormatInt(o.Jitter.Milliseconds(), 10),
			"CHAOS_PORTS":     strings.Join(ports, ","),
		}, o.Duration)
	})
}

// Loss drops a share (0 < percent <= 100) of the packets the node sends.
func (c *Chaos) Loss(ctx context.Context, env, node string, percent float64, d time.Duration) (Fault, error) {
	if percent <= 0 || percent > 100 {
		return Fault{}, errors.New("loss must be a percentage between 0 and 100, e.g. 10")
	}
	spec := strconv.FormatFloat(percent, 'g', -1, 64) + "%"
	return c.inject(ctx, env, node, Loss, spec, d, func(target container.Summary) client.ContainerCreateOptions {
		return c.netHelper(env, node, target, Loss, map[string]string{
			"CHAOS_LOSS": strconv.FormatFloat(percent/100, 'f', 4, 64),
		}, d)
	})
}

// PauseNode freezes every process of the node (docker pause) for d.
func (c *Chaos) PauseNode(ctx context.Context, env, node string, d time.Duration) (Fault, error) {
	return c.inject(ctx, env, node, Pause, "", d, func(target container.Summary) client.ContainerCreateOptions {
		return c.dockerHelper(env, node, Pause, "docker pause", "docker unpause", d)
	})
}

// KillNode kills the node (SIGKILL) and starts it again after d. With d = 0
// it stays down until `envforge chaos heal`.
func (c *Chaos) KillNode(ctx context.Context, env, node string, d time.Duration) (Fault, error) {
	return c.inject(ctx, env, node, Kill, "", d, func(target container.Summary) client.ContainerCreateOptions {
		return c.dockerHelper(env, node, Kill, "docker kill", "docker start", d)
	})
}

// Partition cuts every node of group a off from every node of group b, in both
// directions. An empty b means every other node of the environment. The
// helpers run on the nodes of a only: dropping a node's incoming and outgoing
// packets is enough to block a connection both ways.
func (c *Chaos) Partition(ctx context.Context, env string, a, b []string, d time.Duration) ([]Fault, error) {
	ctrs, err := c.list(ctx, labels.EnvFilter(env))
	if err != nil {
		return nil, err
	}
	ips, hosts := map[string]string{}, map[string]string{}
	for _, ctr := range ctrs.Items {
		if node := ctr.Labels[labels.Node]; node != "" {
			ips[node], hosts[node] = nodeIP(ctr, env), hostOf(ctr)
		}
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("environment %q is not running", env)
	}
	inA := map[string]bool{}
	for _, n := range a {
		if _, ok := ips[n]; !ok {
			return nil, fmt.Errorf("unknown node %q in %s (nodes: %s)", n, env, strings.Join(sortedKeys(ips), ", "))
		}
		inA[n] = true
	}
	if len(b) == 0 {
		for _, n := range sortedKeys(ips) {
			if !inA[n] {
				b = append(b, n)
			}
		}
	}
	var peers []string
	for _, n := range b {
		ip, ok := ips[n]
		switch {
		case !ok:
			return nil, fmt.Errorf("unknown node %q in %s (nodes: %s)", n, env, strings.Join(sortedKeys(ips), ", "))
		case inA[n]:
			return nil, fmt.Errorf("node %s is on both sides of the partition", n)
		case ip == "":
			return nil, fmt.Errorf("node %s has no address on the environment network (is it running?)", n)
		}
		peers = append(peers, ip)
	}
	if len(a) == 0 || len(b) == 0 {
		return nil, errors.New("a partition needs nodes on both sides")
	}
	// Across hosts, a node is reached at its host's IP (port-routed networking):
	// cutting it off would cut off every node of that host. Not supported yet.
	for _, n := range a {
		for _, m := range b {
			if hosts[n] != hosts[m] {
				return nil, fmt.Errorf("%s (host %s) and %s (host %s) are on different hosts: partitions work between nodes of the same host for now", n, hosts[n], m, hosts[m])
			}
		}
	}

	spec := "from " + strings.Join(b, ",")
	var faults []Fault
	for _, node := range a {
		f, err := c.inject(ctx, env, node, Partition, spec, d, func(target container.Summary) client.ContainerCreateOptions {
			return c.netHelper(env, node, target, Partition, map[string]string{
				"CHAOS_PEERS": strings.Join(peers, ","), "CHAOS_PEER_NAMES": strings.Join(b, ","),
			}, d)
		})
		if err != nil {
			for _, done := range faults { // all or nothing: undo the sides already cut
				_, _ = c.forID(done.Container).ContainerStop(ctx, done.Container, client.ContainerStopOptions{})
			}
			return nil, err
		}
		faults = append(faults, f)
	}
	return faults, nil
}

// StressOptions configures a stress fault.
type StressOptions struct {
	CPU      int  // busy CPU workers
	MemoryMB int  // memory to allocate and keep resident
	Neighbor bool // run next to the node (load the host) instead of inside its limits
	Duration time.Duration
}

// Stress loads a node with CPU workers and/or allocated memory. By default the
// helper runs inside the node's cgroup, so the load counts against the node's
// own cpus and memory limits (cgroup v1, as on Docker Desktop). With Neighbor
// it runs unconstrained beside it: a noisy neighbour that loads the whole host.
func (c *Chaos) Stress(ctx context.Context, env, node string, o StressOptions) (Fault, error) {
	if o.CPU < 0 || o.MemoryMB < 0 || (o.CPU == 0 && o.MemoryMB == 0) {
		return Fault{}, errors.New("give --cpu workers and/or --memory to allocate")
	}
	if !o.Neighbor {
		// Nesting under the node's cgroup needs cgroup v1; on cgroup v2 hosts
		// (e.g. Raspberry Pi OS Bookworm) fall back to a noisy neighbour (ADR-0035).
		if target, err := c.target(ctx, env, node); err == nil {
			if inf, ok := c.forID(target.ID).(host.Infoer); ok {
				if f, err := host.GetFacts(ctx, inf); err == nil && f.CgroupVersion == "2" {
					o.Neighbor = true
					if c.Out != nil {
						fmt.Fprintf(c.Out, "note: %s runs on a cgroup v2 host: stressing beside it (--neighbor)\n", node)
					}
				}
			}
		}
	}
	var parts []string
	if o.CPU > 0 {
		parts = append(parts, fmt.Sprintf("%d cpu", o.CPU))
	}
	if o.MemoryMB > 0 {
		parts = append(parts, fmt.Sprintf("%dMiB", o.MemoryMB))
	}
	spec := strings.Join(parts, " + ")
	if o.Neighbor {
		spec += " (neighbor)"
	}
	f, err := c.inject(ctx, env, node, Stress, spec, o.Duration, func(target container.Summary) client.ContainerCreateOptions {
		opts := c.netHelper(env, node, target, Stress, map[string]string{
			"CHAOS_CPU": strconv.Itoa(o.CPU), "CHAOS_MEMORY_MB": strconv.Itoa(o.MemoryMB),
		}, o.Duration)
		opts.HostConfig = &container.HostConfig{}
		if !o.Neighbor {
			// A child of the node's cgroup shares its limits (cgroupfs driver: /docker/<id>).
			opts.HostConfig.CgroupParent = "/docker/" + target.ID
		}
		return opts
	})
	if err != nil && !o.Neighbor && strings.Contains(err.Error(), "start chaos helper") {
		return Fault{}, fmt.Errorf("%w\nstress inside a node's limits needs cgroup v1 (Docker Desktop); on cgroup v2 hosts use --neighbor", err)
	}
	return f, err
}

// nodeIP returns the node's address on the environment network.
func nodeIP(ctr container.Summary, env string) string {
	if ctr.NetworkSettings == nil {
		return ""
	}
	if ep := ctr.NetworkSettings.Networks["envforge-"+env]; ep != nil && ep.IPAddress.IsValid() {
		return ep.IPAddress.String()
	}
	return ""
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Restart stops the node gracefully and starts it again.
func (c *Chaos) Restart(ctx context.Context, env, node string) error {
	target, err := c.target(ctx, env, node)
	if err != nil {
		return err
	}
	if _, err := c.forID(target.ID).ContainerStop(ctx, target.ID, client.ContainerStopOptions{}); err != nil {
		return fmt.Errorf("stop %s: %w", node, err)
	}
	if _, err := c.forID(target.ID).ContainerStart(ctx, target.ID, client.ContainerStartOptions{}); err != nil {
		return fmt.Errorf("start %s: %w", node, err)
	}
	return nil
}

// List returns the faults of an environment (all environments if env is ""),
// active ones first.
func (c *Chaos) List(ctx context.Context, env string) ([]Fault, error) {
	f := labels.ManagedFilter().Add("label", labels.Chaos)
	if env != "" {
		f = labels.EnvFilter(env).Add("label", labels.Chaos)
	}
	res, err := c.list(ctx, f)
	if err != nil {
		return nil, fmt.Errorf("list chaos helpers: %w", err)
	}
	out := make([]Fault, 0, len(res.Items))
	for _, ctr := range res.Items {
		out = append(out, fromLabels(ctr))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Running != out[j].Running {
			return out[i].Running
		}
		return out[i].Env+out[i].Target+out[i].Kind < out[j].Env+out[j].Target+out[j].Kind
	})
	return out, nil
}

// HealResult reports what Heal changed.
type HealResult struct {
	Reverted []Fault  // faults whose helper was stopped (the helper reverts the fault)
	Started  []string // nodes that were not running and were started
}

// Heal reverts every active fault of the environment (only those on node, if
// set), removes finished helpers, and starts the nodes that are not running.
func (c *Chaos) Heal(ctx context.Context, env, node string) (HealResult, error) {
	var r HealResult
	faults, err := c.List(ctx, env)
	if err != nil {
		return r, err
	}
	var errs []error
	for _, f := range faults {
		if node != "" && f.Target != node {
			continue
		}
		if !f.Running {
			continue
		}
		// Stopping the helper reverts the fault. The stopped helper is kept (shown as
		// "reverted" by `chaos list`) so the log shipper can still read its last lines;
		// the next fault of the same kind on the node, or `envforge down`, removes it.
		if _, err := c.forID(f.Container).ContainerStop(ctx, f.Container, client.ContainerStopOptions{}); err != nil {
			errs = append(errs, fmt.Errorf("revert %s: %w", f.Describe(), err))
			continue
		}
		r.Reverted = append(r.Reverted, f)
	}

	nodes, err := c.list(ctx, labels.EnvFilter(env))
	if err != nil {
		return r, errors.Join(append(errs, err)...)
	}
	for _, n := range nodes.Items {
		name := n.Labels[labels.Node]
		if name == "" || (node != "" && name != node) || n.State == container.StateRunning || n.State == container.StatePaused {
			continue
		}
		if _, err := c.forID(n.ID).ContainerStart(ctx, n.ID, client.ContainerStartOptions{}); err != nil {
			errs = append(errs, fmt.Errorf("start %s: %w", name, err))
			continue
		}
		r.Started = append(r.Started, name)
	}
	sort.Strings(r.Started)
	return r, errors.Join(errs...)
}

// HelperName is the container name of a fault's helper.
func HelperName(env, kind, node string) string { return env + "-chaos-" + kind + "-" + node }

// inject creates and starts a helper and waits until it reports the fault as active.
func (c *Chaos) inject(ctx context.Context, env, node, kind, spec string, d time.Duration,
	build func(target container.Summary) client.ContainerCreateOptions) (Fault, error) {
	if d < 0 {
		return Fault{}, errors.New("duration must not be negative")
	}
	target, err := c.target(ctx, env, node)
	if err != nil {
		return Fault{}, err
	}
	// Conflicts first: a paused node is "not running" because of the active pause fault.
	if err := c.checkConflicts(ctx, env, node, kind); err != nil {
		return Fault{}, err
	}
	if target.State != container.StateRunning {
		return Fault{}, fmt.Errorf("node %s is %s, not running (envforge chaos heal starts it)", node, target.State)
	}

	opts := build(target)
	opts.Name = HelperName(env, kind, node)
	dc := c.forID(target.ID) // the helper runs next to its target, on the same daemon
	ex := &executor.Executor{Docker: dc, Out: c.Out}
	if err := ex.EnsureImage(ctx, opts.Config.Image); err != nil {
		return Fault{}, err
	}

	// Only now: the first pull of a helper image can take a minute on a small host.
	opts.Config.Labels = map[string]string{
		labels.Managed: "true", labels.Env: env, labels.Host: hostOf(target),
		labels.Chaos: kind, labels.ChaosTarget: node, labels.ChaosSpec: spec,
	}
	until := time.Time{}
	if d > 0 {
		until = c.now().Add(d).UTC().Truncate(time.Second)
		opts.Config.Labels[labels.ChaosUntil] = until.Format(time.RFC3339)
	}
	res, err := dc.ContainerCreate(ctx, opts)
	if err != nil {
		return Fault{}, fmt.Errorf("create chaos helper: %w", err)
	}
	c.remember(res.ID, dc)
	if _, err := dc.ContainerStart(ctx, res.ID, client.ContainerStartOptions{}); err != nil {
		c.remove(res.ID)
		return Fault{}, fmt.Errorf("start chaos helper: %w", err)
	}
	if err := c.waitInjected(ctx, res.ID); err != nil {
		c.remove(res.ID)
		return Fault{}, err
	}
	return Fault{Kind: kind, Env: env, Target: node, Spec: spec, Until: until, Running: true, Container: res.ID}, nil
}

// target returns the node's container, in any state.
func (c *Chaos) target(ctx context.Context, env, node string) (container.Summary, error) {
	res, err := c.list(ctx, labels.EnvFilter(env))
	if err != nil {
		return container.Summary{}, err
	}
	var names []string
	for _, ctr := range res.Items {
		name := ctr.Labels[labels.Node]
		if name == "" {
			continue
		}
		if name == node {
			return ctr, nil
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return container.Summary{}, fmt.Errorf("environment %q is not running", env)
	}
	sort.Strings(names)
	return container.Summary{}, fmt.Errorf("unknown node %q in %s (nodes: %s)", node, env, strings.Join(names, ", "))
}

// checkConflicts refuses a second fault of the same kind on a node, and
// pause together with kill. Finished helpers of the same name are removed.
func (c *Chaos) checkConflicts(ctx context.Context, env, node, kind string) error {
	faults, err := c.List(ctx, env)
	if err != nil {
		return err
	}
	process := map[string]bool{Pause: true, Kill: true}
	for _, f := range faults {
		if f.Target != node {
			continue
		}
		if !f.Running {
			if f.Kind == kind {
				c.remove(f.Container)
			}
			continue
		}
		if f.Kind == kind || (process[f.Kind] && process[kind]) {
			return fmt.Errorf("%s is already active; revert it first: envforge chaos heal %s", f.Describe(), node)
		}
	}
	return nil
}

// netHelper runs agent.py in the node's network namespace.
func (c *Chaos) netHelper(env, node string, target container.Summary, kind string, env2 map[string]string, d time.Duration) client.ContainerCreateOptions {
	vars := map[string]string{
		"CHAOS_KIND":     kind,
		"CHAOS_TARGET":   env + "/" + node,
		"CHAOS_DURATION": strconv.FormatFloat(d.Seconds(), 'f', 0, 64),
	}
	for k, v := range env2 {
		vars[k] = v
	}
	var envList []string
	for k, v := range vars {
		envList = append(envList, k+"="+v)
	}
	sort.Strings(envList)
	return client.ContainerCreateOptions{
		Config: &container.Config{Image: NetImage, Env: envList, Cmd: []string{"python3", "-u", "-c", agentScript}},
		HostConfig: &container.HostConfig{
			NetworkMode: container.NetworkMode("container:" + target.ID),
			CapAdd:      []string{"NET_ADMIN"},
		},
	}
}

// dockerHelper runs `apply` on the node's container through the Docker socket
// and `revert` after d, or when stopped.
func (c *Chaos) dockerHelper(env, node, kind, apply, revert string, d time.Duration) client.ContainerCreateOptions {
	ctr := executor.ContainerName(env, node)
	wait := "sleep 2147483647 & wait $!" // until healed
	until := " until healed"
	if d > 0 {
		wait = fmt.Sprintf("sleep %d & wait $!", int(d.Seconds()))
		until = fmt.Sprintf(" for %ds", int(d.Seconds()))
	}
	script := fmt.Sprintf(`set -u
%[1]s %[2]s >/dev/null || { echo "envforge-chaos failed: %[1]s %[2]s"; exit 1; }
echo "envforge-chaos injected %[3]s on %[4]s/%[5]s%[6]s"
revert() { %[7]s %[2]s >/dev/null 2>&1; echo "envforge-chaos reverted %[3]s on %[4]s/%[5]s"; exit 0; }
trap revert TERM INT
%[8]s
revert`, apply, ctr, kind, env, node, until, revert, wait)
	return client.ContainerCreateOptions{
		Config: &container.Config{Image: DockerImage, Cmd: []string{"sh", "-c", script}},
		HostConfig: &container.HostConfig{
			Mounts: []mount.Mount{{Type: mount.TypeBind, Source: "/var/run/docker.sock", Target: "/var/run/docker.sock"}},
		},
	}
}

// waitInjected waits for the helper's "injected" line, or reports why it failed.
func (c *Chaos) waitInjected(ctx context.Context, id string) error {
	interval := c.PollInterval
	if interval == 0 {
		interval = 300 * time.Millisecond
	}
	deadline := time.Now().Add(injectTimeout)
	for {
		logs := c.logs(ctx, id)
		if strings.Contains(logs, "envforge-chaos injected") {
			return nil
		}
		res, err := c.forID(id).ContainerInspect(ctx, id, client.ContainerInspectOptions{})
		if err != nil {
			return fmt.Errorf("inspect chaos helper: %w", err)
		}
		if st := res.Container.State; st != nil && !st.Running && st.Status != container.StateCreated {
			return fmt.Errorf("chaos helper failed (exit %d):\n%s", st.ExitCode, indent(c.logs(ctx, id)))
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("chaos helper did not report the fault within %s:\n%s", injectTimeout, indent(logs))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}

func (c *Chaos) logs(ctx context.Context, id string) string {
	rc, err := c.forID(id).ContainerLogs(ctx, id, client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true})
	if err != nil {
		return ""
	}
	defer rc.Close()
	var buf bytes.Buffer
	_, _ = stdcopy.StdCopy(&buf, &buf, rc)
	return buf.String()
}

func (c *Chaos) remove(id string) {
	_, _ = c.forID(id).ContainerRemove(context.Background(), id, client.ContainerRemoveOptions{Force: true})
}

func (c *Chaos) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func fromLabels(ctr container.Summary) Fault {
	f := Fault{
		Kind: ctr.Labels[labels.Chaos], Env: ctr.Labels[labels.Env], Target: ctr.Labels[labels.ChaosTarget],
		Spec: ctr.Labels[labels.ChaosSpec], Running: ctr.State == container.StateRunning, Container: ctr.ID,
	}
	if u := ctr.Labels[labels.ChaosUntil]; u != "" {
		f.Until, _ = time.Parse(time.RFC3339, u)
	}
	return f
}

func indent(s string) string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return "  (no output)"
	}
	return "  " + strings.ReplaceAll(s, "\n", "\n  ")
}
