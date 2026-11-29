package experiment

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/FabioGentili99/envforge/internal/chaos"
	"github.com/FabioGentili99/envforge/internal/monitor"
)

const valid = `apiVersion: envforge/v1
kind: Experiment
name: kafka-latency
steadyState:
  - name: lag is low
    query: sum(kafka_consumergroup_lag{env="$env"})
    below: 1000
faults:
  - latency: { node: kafka, delay: 200ms }
duration: 60s
during:
  - name: flushes stay fast enough
    query: flush_p95
    below: 1
  - name: lag grows
    query: sum(kafka_consumergroup_lag{env="$env"})
    above: 100
    eventually: true
recovery:
  within: 30s
`

func TestParseValid(t *testing.T) {
	e, err := Parse([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	if e.Faults[0].Latency.Delay != 200*time.Millisecond || e.GraceOrDefault() != DefaultGrace || e.RecoveryOrDefault() != 30*time.Second {
		t.Errorf("parsed = %+v", e)
	}
	if q := e.SteadyState[0].QueryFor("etl"); q != `sum(kafka_consumergroup_lag{env="etl"})` {
		t.Errorf("QueryFor = %s", q)
	}
}

func TestValidateReportsEveryProblem(t *testing.T) {
	bad := `apiVersion: envforge/v1
kind: Experiment
steadyState:
  - name: x
    query: up
    below: 1
    above: 0
    eventually: true
faults:
  - latency: { node: kafka, delay: 200ms }
    loss: { node: kafka, percent: 10 }
  - stress: { node: kafka }
duration: 10s
during:
  - name: y
    query: up
    below: 1
`
	_, err := Parse([]byte(bad))
	if err == nil {
		t.Fatal("want errors")
	}
	for _, want := range []string{"name is required", "exactly one of below or above", "eventually only applies to during",
		"faults[0]: set exactly one", "faults[1]: stress needs", "grace (15s) must be shorter than duration (10s)"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("errors lack %q:\n%v", want, err)
		}
	}
	if _, err := Parse([]byte(valid + "typo: 1\n")); err == nil {
		t.Error("unknown fields must be rejected")
	}
}

// Every example experiment must parse.
func TestExampleExperiments(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("..", "..", "examples", "*", "experiments", "*.yaml"))
	if len(files) == 0 {
		t.Fatal("no example experiments found")
	}
	for _, f := range files {
		if _, err := Load(f); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}

// --- runner ------------------------------------------------------------------

// fakeClock advances only when the runner sleeps.
type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }
func (c *fakeClock) sleep(_ context.Context, d time.Duration) error {
	c.t = c.t.Add(d)
	return nil
}

// fakeProm answers queries with a function of the elapsed time and phase.
type fakeProm struct {
	clock *fakeClock
	start time.Time
	value func(query string, elapsed time.Duration) (float64, error)
}

func (p *fakeProm) Value(_ context.Context, q string) (float64, error) {
	return p.value(q, p.clock.now().Sub(p.start))
}

type fakeChaos struct {
	injected []string
	healed   int
	failOn   string
}

func (f *fakeChaos) Latency(_ context.Context, env, node string, o chaos.LatencyOptions) (chaos.Fault, error) {
	if f.failOn == "latency" {
		return chaos.Fault{}, fmt.Errorf("node %s is exited", node)
	}
	f.injected = append(f.injected, fmt.Sprintf("latency %s %s for %s", node, o.Delay, o.Duration))
	return chaos.Fault{Kind: "latency", Env: env, Target: node, Spec: "+" + o.Delay.String()}, nil
}
func (f *fakeChaos) Loss(context.Context, string, string, float64, time.Duration) (chaos.Fault, error) {
	return chaos.Fault{}, nil
}
func (f *fakeChaos) Partition(context.Context, string, []string, []string, time.Duration) ([]chaos.Fault, error) {
	return nil, nil
}
func (f *fakeChaos) Stress(context.Context, string, string, chaos.StressOptions) (chaos.Fault, error) {
	return chaos.Fault{}, nil
}
func (f *fakeChaos) PauseNode(context.Context, string, string, time.Duration) (chaos.Fault, error) {
	return chaos.Fault{}, nil
}
func (f *fakeChaos) KillNode(context.Context, string, string, time.Duration) (chaos.Fault, error) {
	return chaos.Fault{}, nil
}
func (f *fakeChaos) Heal(context.Context, string, string) (chaos.HealResult, error) {
	f.healed++
	return chaos.HealResult{}, nil
}

// scenario: lag starts at 10, grows during the 60s fault (from 15s on), drains 20s after healing.
func lagScenario(q string, el time.Duration) (float64, error) {
	if q == "flush_p95" {
		return 0.3, nil
	}
	switch {
	case el < 15*time.Second:
		return 10, nil
	case el < 60*time.Second:
		return 500, nil
	case el < 80*time.Second:
		return 1500, nil
	}
	return 20, nil
}

func newRunner(value func(string, time.Duration) (float64, error)) (*Runner, *fakeChaos) {
	clock := &fakeClock{t: time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)}
	fc := &fakeChaos{}
	return &Runner{
		Prom: &fakeProm{clock: clock, start: clock.t, value: value}, Chaos: fc,
		Interval: 5 * time.Second, Now: clock.now, Sleep: clock.sleep,
	}, fc
}

func TestRunPasses(t *testing.T) {
	e, _ := Parse([]byte(valid))
	r, fc := newRunner(lagScenario)
	rep, err := r.Run(context.Background(), e, "etl")
	if err != nil {
		t.Fatal(err)
	}
	if rep.Result != Passed {
		t.Fatalf("result = %s (%s); checks: %+v", rep.Result, rep.Reason, rep.Checks)
	}
	if len(fc.injected) != 1 || !strings.Contains(fc.injected[0], "latency kafka 200ms") {
		t.Errorf("injected = %v", fc.injected)
	}
	if !strings.Contains(fc.injected[0], "for 2m15s") {
		t.Errorf("faults must outlive the experiment (duration + grace + 1m), got %s", fc.injected[0])
	}
	if fc.healed == 0 {
		t.Error("faults must be healed")
	}
	if rep.RecoveredAfter != 20*time.Second {
		t.Errorf("recovered after %s, want 20s", rep.RecoveredAfter)
	}
	if !strings.Contains(rep.Summary(), "passed, recovered in 20s") {
		t.Errorf("summary = %s", rep.Summary())
	}
	if _, err := json.Marshal(rep); err != nil {
		t.Errorf("report must be JSON-encodable: %v", err)
	}
}

func TestRunFailsWhenHypothesisIsViolated(t *testing.T) {
	e, _ := Parse([]byte(valid))
	r, _ := newRunner(func(q string, el time.Duration) (float64, error) {
		if q == "flush_p95" && el > 30*time.Second {
			return 2.5, nil // too slow
		}
		return lagScenario(q, el)
	})
	rep, _ := r.Run(context.Background(), e, "etl")
	if rep.Result != Failed || !strings.Contains(rep.Reason, "flushes stay fast enough") {
		t.Errorf("result = %s (%s)", rep.Result, rep.Reason)
	}
	for _, c := range rep.Checks {
		if c.Name == "flushes stay fast enough" && c.Worst != 2.5 {
			t.Errorf("worst = %v, want 2.5", c.Worst)
		}
	}
}

func TestRunAbortsWithoutSteadyState(t *testing.T) {
	e, _ := Parse([]byte(valid))
	r, fc := newRunner(func(string, time.Duration) (float64, error) { return 5000, nil })
	rep, err := r.Run(context.Background(), e, "etl")
	if err != nil || rep.Result != Aborted {
		t.Fatalf("result = %s, err = %v", rep.Result, err)
	}
	if len(fc.injected) != 0 || fc.healed != 0 {
		t.Error("nothing may be injected without a steady state")
	}
}

func TestRunFailsWithoutRecovery(t *testing.T) {
	e, _ := Parse([]byte(valid))
	r, _ := newRunner(func(q string, el time.Duration) (float64, error) {
		if el >= 60*time.Second && q != "flush_p95" {
			return 5000, nil // never drains
		}
		return lagScenario(q, el)
	})
	rep, _ := r.Run(context.Background(), e, "etl")
	if rep.Result != Failed || !strings.Contains(rep.Reason, "no steady state within 30s") {
		t.Errorf("result = %s (%s)", rep.Result, rep.Reason)
	}
}

func TestRunHealsWhenInjectionFails(t *testing.T) {
	e, _ := Parse([]byte(valid))
	r, fc := newRunner(lagScenario)
	fc.failOn = "latency"
	rep, _ := r.Run(context.Background(), e, "etl")
	if rep.Result != Failed || !strings.Contains(rep.Reason, "could not inject") || fc.healed == 0 {
		t.Errorf("result = %s (%s), healed = %d", rep.Result, rep.Reason, fc.healed)
	}
}

func TestNoDataDuringFails(t *testing.T) {
	e, _ := Parse([]byte(valid))
	r, _ := newRunner(func(q string, el time.Duration) (float64, error) {
		if q == "flush_p95" {
			return 0, monitor.ErrNoData
		}
		return lagScenario(q, el)
	})
	rep, _ := r.Run(context.Background(), e, "etl")
	if rep.Result != Failed {
		t.Errorf("a during check without data must fail, got %s", rep.Result)
	}
}

// Ctrl+C during the experiment cancels the context: the faults must still be healed.
func TestRunHealsWhenInterrupted(t *testing.T) {
	e, _ := Parse([]byte(valid))
	r, fc := newRunner(lagScenario)
	ctx, cancel := context.WithCancel(context.Background())
	clock := r.Sleep
	r.Sleep = func(c context.Context, d time.Duration) error {
		if len(fc.injected) > 0 { // interrupted while observing
			cancel()
			return c.Err()
		}
		return clock(c, d)
	}
	_, err := r.Run(ctx, e, "etl")
	if err == nil {
		t.Error("an interrupted run returns the context error")
	}
	if fc.healed == 0 {
		t.Error("faults must be healed after an interruption")
	}
}
