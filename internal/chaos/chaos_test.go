package chaos

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"

	"github.com/FabioGentili99/envforge/internal/dockertest"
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
