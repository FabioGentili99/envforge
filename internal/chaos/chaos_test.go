package chaos

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	dnetwork "github.com/moby/moby/api/types/network"

	"github.com/FabioGentili99/envforge/internal/dockertest"
	"github.com/FabioGentili99/envforge/internal/host"
	"github.com/FabioGentili99/envforge/internal/labels"
)

func setup(t *testing.T) (*Chaos, *dockertest.Fake) {
	t.Helper()
	f := dockertest.New()
	for _, n := range []string{"kafka", "processor"} {
		f.Containers = append(f.Containers, container.Summary{ID: "etl-" + n, Labels: labels.ForNode("etl", n), State: container.StateRunning})
	}
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	return &Chaos{Docker: f, Now: func() time.Time { return now }, PollInterval: time.Millisecond}, f
}

// helperReports makes the fake helper print its "injected" line.
func helperReports(f *dockertest.Fake, kind, node string) {
	f.Logs[HelperName("etl", kind, node)] = "envforge-chaos injected " + kind + "\n"
}

func TestLatencyCreatesNetworkHelper(t *testing.T) {
	c, f := setup(t)
	helperReports(f, Latency, "kafka")

	fault, err := c.Latency(context.Background(), "etl", "kafka", LatencyOptions{Delay: 200 * time.Millisecond, Jitter: 50 * time.Millisecond, Ports: []int{9092}, Duration: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if fault.Spec != "+200ms ±50ms" || !fault.Until.Equal(time.Date(2026, 11, 29, 12, 1, 0, 0, time.UTC)) {
		t.Errorf("fault = %+v", fault)
	}
	h := f.Created["etl-chaos-latency-kafka"]
	if h.HostConfig.NetworkMode != "container:etl-kafka" || !slices.Contains(h.HostConfig.CapAdd, "NET_ADMIN") {
		t.Errorf("helper must join the node's network namespace with NET_ADMIN: %+v", h.HostConfig)
	}
	for _, want := range []string{"CHAOS_KIND=latency", "CHAOS_DELAY_MS=200", "CHAOS_JITTER_MS=50", "CHAOS_PORTS=9092", "CHAOS_DURATION=60"} {
		if !slices.Contains(h.Config.Env, want) {
			t.Errorf("env %v lacks %s", h.Config.Env, want)
		}
	}
	l := h.Config.Labels
	if l[labels.Chaos] != Latency || l[labels.ChaosTarget] != "kafka" || l[labels.Env] != "etl" || labels.IsNode(l) {
		t.Errorf("labels = %v: a helper is labelled as a fault, not as a node", l)
	}
	if l[labels.ChaosUntil] != "2026-11-29T12:01:00Z" {
		t.Errorf("until label = %q", l[labels.ChaosUntil])
	}
}

func TestPauseAndKillUseDockerHelper(t *testing.T) {
	c, f := setup(t)
	helperReports(f, Kill, "processor")
	if _, err := c.KillNode(context.Background(), "etl", "processor", 0); err != nil {
		t.Fatal(err)
	}
	h := f.Created["etl-chaos-kill-processor"]
	script := strings.Join(h.Config.Cmd, " ")
	for _, want := range []string{"docker kill etl-processor", "docker start etl-processor", "trap revert TERM INT", "until healed"} {
		if !strings.Contains(script, want) {
			t.Errorf("script lacks %q:\n%s", want, script)
		}
	}
	if len(h.HostConfig.Mounts) != 1 || h.HostConfig.Mounts[0].Target != "/var/run/docker.sock" {
		t.Errorf("mounts = %+v", h.HostConfig.Mounts)
	}
	if _, ok := h.Config.Labels[labels.ChaosUntil]; ok {
		t.Error("a fault until healed has no until label")
	}

	// pause and kill exclude each other on the same node.
	helperReports(f, Pause, "processor")
	_, err := c.PauseNode(context.Background(), "etl", "processor", time.Minute)
	if err == nil || !strings.Contains(err.Error(), "kill on etl/processor is already active") {
		t.Errorf("err = %v, want a conflict", err)
	}
}

func TestSameKindTwiceIsRefusedButOtherKindsCombine(t *testing.T) {
	c, f := setup(t)
	helperReports(f, Latency, "kafka")
	helperReports(f, Loss, "kafka")
	ctx := context.Background()
	if _, err := c.Latency(ctx, "etl", "kafka", LatencyOptions{Delay: time.Second}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Latency(ctx, "etl", "kafka", LatencyOptions{Delay: time.Second}); err == nil {
		t.Error("a second latency fault on the same node must be refused")
	}
	if _, err := c.Loss(ctx, "etl", "kafka", 10, 0); err != nil {
		t.Errorf("latency and loss combine: %v", err)
	}
}

func TestHelperFailureIsReported(t *testing.T) {
	c, f := setup(t)
	name := HelperName("etl", Latency, "kafka")
	f.Logs[name] = "envforge-chaos failed: the node listens on no TCP port\n"
	f.ExitCode[name] = 1

	_, err := c.Latency(context.Background(), "etl", "kafka", LatencyOptions{Delay: time.Second})
	if err == nil || !strings.Contains(err.Error(), "listens on no TCP port") {
		t.Fatalf("err = %v, want the helper's output", err)
	}
	for _, ctr := range f.Containers {
		if ctr.ID == name {
			t.Error("a failed helper must be removed")
		}
	}
}

func TestValidation(t *testing.T) {
	c, _ := setup(t)
	ctx := context.Background()
	cases := map[string]error{}
	_, cases["latency 0"] = c.Latency(ctx, "etl", "kafka", LatencyOptions{})
	_, cases["jitter > delay"] = c.Latency(ctx, "etl", "kafka", LatencyOptions{Delay: time.Millisecond, Jitter: time.Second})
	_, cases["loss 0"] = c.Loss(ctx, "etl", "kafka", 0, 0)
	_, cases["loss 150"] = c.Loss(ctx, "etl", "kafka", 150, 0)
	_, cases["unknown node"] = c.PauseNode(ctx, "etl", "nope", 0)
	_, cases["no env"] = c.PauseNode(ctx, "other", "kafka", 0)
	for name, err := range cases {
		if err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	if !strings.Contains(cases["unknown node"].Error(), "nodes: kafka, processor") {
		t.Errorf("unknown node error should list the nodes: %v", cases["unknown node"])
	}
}

func TestHealRevertsFaultsAndStartsNodes(t *testing.T) {
	c, f := setup(t)
	helperReports(f, Latency, "kafka")
	ctx := context.Background()
	if _, err := c.Latency(ctx, "etl", "kafka", LatencyOptions{Delay: time.Second}); err != nil {
		t.Fatal(err)
	}
	f.SetState("etl-processor", container.StateExited) // killed or crashed

	r, err := c.Heal(ctx, "etl", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Reverted) != 1 || r.Reverted[0].Kind != Latency || !slices.Equal(r.Started, []string{"processor"}) {
		t.Errorf("heal = %+v", r)
	}
	if f.EventIndex("stop:etl-chaos-latency-kafka") < 0 {
		t.Error("heal must stop the helper (which reverts the fault)")
	}
	faults, _ := c.List(ctx, "etl")
	if len(faults) != 1 || faults[0].Running {
		t.Errorf("the reverted helper stays listed until the next fault or down: %+v", faults)
	}
	if again, _ := c.Heal(ctx, "etl", ""); len(again.Reverted)+len(again.Started) != 0 {
		t.Errorf("second heal must be a no-op: %+v", again)
	}
}

// withIPs gives the fake's nodes addresses on the environment network.
func withIPs(f *dockertest.Fake) {
	for i := range f.Containers {
		ip := netip.MustParseAddr(fmt.Sprintf("172.18.0.%d", i+2))
		f.Containers[i].NetworkSettings = &container.NetworkSettingsSummary{
			Networks: map[string]*dnetwork.EndpointSettings{"envforge-etl": {IPAddress: ip}},
		}
	}
}

func TestPartitionCutsGroupOffFromTheRest(t *testing.T) {
	c, f := setup(t)
	f.Containers = append(f.Containers, container.Summary{ID: "etl-warehouse", Labels: labels.ForNode("etl", "warehouse"), State: container.StateRunning})
	withIPs(f) // kafka .2, processor .3, warehouse .4
	helperReports(f, Partition, "processor")

	faults, err := c.Partition(context.Background(), "etl", []string{"processor"}, nil, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(faults) != 1 || faults[0].Spec != "from kafka,warehouse" {
		t.Fatalf("faults = %+v, want one helper on processor cutting off everyone else", faults)
	}
	env := f.Created["etl-chaos-partition-processor"].Config.Env
	if !slices.Contains(env, "CHAOS_PEERS=172.18.0.2,172.18.0.4") || !slices.Contains(env, "CHAOS_KIND=partition") {
		t.Errorf("env = %v", env)
	}
}

func TestPartitionErrors(t *testing.T) {
	c, f := setup(t)
	withIPs(f)
	ctx := context.Background()
	if _, err := c.Partition(ctx, "etl", []string{"kafka"}, []string{"kafka"}, 0); err == nil || !strings.Contains(err.Error(), "both sides") {
		t.Errorf("same node on both sides: %v", err)
	}
	if _, err := c.Partition(ctx, "etl", []string{"nope"}, nil, 0); err == nil || !strings.Contains(err.Error(), "unknown node") {
		t.Errorf("unknown node: %v", err)
	}
	if _, err := c.Partition(ctx, "etl", []string{"kafka", "processor"}, nil, 0); err == nil || !strings.Contains(err.Error(), "both sides") {
		t.Errorf("nobody left on the other side: %v", err)
	}
}

// A partition is all or nothing: if a later side fails, the earlier ones are undone.
func TestPartitionRollsBackOnFailure(t *testing.T) {
	c, f := setup(t)
	f.Containers = append(f.Containers, container.Summary{ID: "etl-warehouse", Labels: labels.ForNode("etl", "warehouse"), State: container.StateRunning})
	withIPs(f)
	helperReports(f, Partition, "kafka")
	bad := HelperName("etl", Partition, "processor")
	f.Logs[bad], f.ExitCode[bad] = "envforge-chaos failed: iptables\n", 1

	if _, err := c.Partition(context.Background(), "etl", []string{"kafka", "processor"}, []string{"warehouse"}, 0); err == nil {
		t.Fatal("want an error")
	}
	if f.EventIndex("stop:etl-chaos-partition-kafka") < 0 {
		t.Error("the side already cut (kafka) must be reverted")
	}
}

func TestStressRunsInsideTheNodesCgroup(t *testing.T) {
	c, f := setup(t)
	helperReports(f, Stress, "kafka")
	ctx := context.Background()
	fault, err := c.Stress(ctx, "etl", "kafka", StressOptions{CPU: 2, MemoryMB: 256})
	if err != nil {
		t.Fatal(err)
	}
	h := f.Created["etl-chaos-stress-kafka"]
	if h.HostConfig.CgroupParent != "/docker/etl-kafka" || fault.Spec != "2 cpu + 256MiB" {
		t.Errorf("cgroup parent = %q, spec = %q", h.HostConfig.CgroupParent, fault.Spec)
	}
	if h.HostConfig.NetworkMode != "" || len(h.HostConfig.CapAdd) != 0 {
		t.Errorf("stress needs no network namespace nor capabilities: %+v", h.HostConfig)
	}
	for _, want := range []string{"CHAOS_KIND=stress", "CHAOS_CPU=2", "CHAOS_MEMORY_MB=256"} {
		if !slices.Contains(h.Config.Env, want) {
			t.Errorf("env lacks %s", want)
		}
	}

	helperReports(f, Stress, "processor")
	if _, err := c.Stress(ctx, "etl", "processor", StressOptions{CPU: 1, Neighbor: true}); err != nil {
		t.Fatal(err)
	}
	if p := f.Created["etl-chaos-stress-processor"].HostConfig.CgroupParent; p != "" {
		t.Errorf("--neighbor runs outside the node's cgroup, got %q", p)
	}
	if _, err := c.Stress(ctx, "etl", "kafka", StressOptions{}); err == nil {
		t.Error("stress without cpu or memory must be refused")
	}
}

// A fault on a node of a remote host runs on that host (ADR-0041).
func TestFaultsOnRemoteNodesRunOnTheirHost(t *testing.T) {
	c, local := setup(t)
	pi := dockertest.New()
	sensor := labels.ForNode("etl", "sensor")
	sensor[labels.Host] = "pi1"
	pi.Containers = append(pi.Containers, container.Summary{ID: "etl-sensor", Labels: sensor, State: container.StateRunning})
	c.Remote = map[string]host.Docker{"pi1": pi}
	pi.Logs[HelperName("etl", Latency, "sensor")] = "envforge-chaos injected latency\n"

	if _, err := c.Latency(context.Background(), "etl", "sensor", LatencyOptions{Delay: time.Second}); err != nil {
		t.Fatal(err)
	}
	h, onPi := pi.Created["etl-chaos-latency-sensor"]
	if !onPi || h.HostConfig.NetworkMode != "container:etl-sensor" || h.Config.Labels[labels.Host] != "pi1" {
		t.Fatalf("helper on pi1: %v, %+v", onPi, h.HostConfig)
	}
	if _, onLocal := local.Created["etl-chaos-latency-sensor"]; onLocal {
		t.Error("the helper must not run on the local host")
	}
	r, err := c.Heal(context.Background(), "etl", "")
	if err != nil || len(r.Reverted) != 1 || pi.EventIndex("stop:etl-chaos-latency-sensor") < 0 {
		t.Errorf("heal = %+v, %v", r, err)
	}
}

func TestPartitionAcrossHostsIsRefused(t *testing.T) {
	c, f := setup(t)
	withIPs(f)
	pi := dockertest.New()
	sensor := labels.ForNode("etl", "sensor")
	sensor[labels.Host] = "pi1"
	pi.Containers = append(pi.Containers, container.Summary{ID: "etl-sensor", Labels: sensor, State: container.StateRunning,
		NetworkSettings: &container.NetworkSettingsSummary{Networks: map[string]*dnetwork.EndpointSettings{"envforge-etl": {IPAddress: netip.MustParseAddr("172.18.0.2")}}}})
	c.Remote = map[string]host.Docker{"pi1": pi}
	_, err := c.Partition(context.Background(), "etl", []string{"sensor"}, []string{"kafka"}, 0)
	if err == nil || !strings.Contains(err.Error(), "different hosts") {
		t.Errorf("err = %v", err)
	}
}
