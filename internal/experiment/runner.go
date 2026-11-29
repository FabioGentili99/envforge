package experiment

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"time"

	"github.com/FabioGentili99/envforge/internal/chaos"
	"github.com/FabioGentili99/envforge/internal/monitor"
	"github.com/FabioGentili99/envforge/internal/spec"
)

// Results of a run.
const (
	Passed  = "passed"
	Failed  = "failed"
	Aborted = "aborted" // the steady state never held: nothing was injected
)

// Querier evaluates a PromQL query to a single number (monitor.Prometheus).
type Querier interface {
	Value(ctx context.Context, query string) (float64, error)
}

// Injector is the part of chaos.Chaos the runner needs.
type Injector interface {
	Latency(ctx context.Context, env, node string, o chaos.LatencyOptions) (chaos.Fault, error)
	Loss(ctx context.Context, env, node string, percent float64, d time.Duration) (chaos.Fault, error)
	Partition(ctx context.Context, env string, a, b []string, d time.Duration) ([]chaos.Fault, error)
	Stress(ctx context.Context, env, node string, o chaos.StressOptions) (chaos.Fault, error)
	PauseNode(ctx context.Context, env, node string, d time.Duration) (chaos.Fault, error)
	KillNode(ctx context.Context, env, node string, d time.Duration) (chaos.Fault, error)
	Heal(ctx context.Context, env, node string) (chaos.HealResult, error)
}

// Runner executes experiments.
type Runner struct {
	Prom     Querier
	Chaos    Injector
	Out      io.Writer
	Interval time.Duration    // sampling interval (default 5s)
	Now      func() time.Time // for tests
	Sleep    func(context.Context, time.Duration) error
}

// Report is the outcome of a run, also saved as JSON.
type Report struct {
	Experiment     string        `json:"experiment"`
	Env            string        `json:"env"`
	Result         string        `json:"result"`
	Reason         string        `json:"reason,omitempty"`
	Started        time.Time     `json:"started"`
	Finished       time.Time     `json:"finished"`
	Faults         []string      `json:"faults"`
	Checks         []CheckResult `json:"checks"`
	RecoveredAfter time.Duration `json:"recoveredAfterNs,omitempty"`
}

// CheckResult is the outcome of one check in one phase.
type CheckResult struct {
	Phase   string  `json:"phase"` // steady, during, recovery
	Name    string  `json:"name"`
	OK      bool    `json:"ok"`
	Detail  string  `json:"detail"`
	Worst   float64 `json:"worst,omitempty"` // the value furthest from the threshold seen
	Samples int     `json:"samples"`
}

// Summary is one line for the history, e.g. "kafka-latency: passed, recovered in 15s".
func (r *Report) Summary() string {
	s := r.Experiment + ": " + r.Result
	switch {
	case r.Result == Passed && r.RecoveredAfter > 0:
		s += ", recovered in " + r.RecoveredAfter.Round(time.Second).String()
	case r.Reason != "":
		s += " (" + r.Reason + ")"
	}
	return s
}

// Run executes the experiment against env. Faults are always healed before
// Run returns, also when ctx is cancelled (Ctrl+C).
func (r *Runner) Run(ctx context.Context, e *Experiment, env string) (rep *Report, err error) {
	rep = &Report{Experiment: e.Name, Env: env, Started: r.now()}
	defer func() { rep.Finished = r.now() }()
	r.logf("Experiment %s on %s\n", e.Name, env)

	// 1. Steady state, before anything is touched.
	r.logf("… checking the steady state (up to %s)\n", e.SteadyTimeoutOrDefault())
	results, ok, err := r.untilAll(ctx, e.SteadyState, env, e.SteadyTimeoutOrDefault(), "steady")
	rep.Checks = append(rep.Checks, results...)
	if err != nil {
		return rep, err
	}
	r.printChecks(results)
	if !ok {
		rep.Result, rep.Reason = Aborted, "the steady state does not hold; nothing was injected"
		return rep, nil
	}

	// 2. Faults. They last a little longer than the experiment so they revert
	// themselves even if envforge dies; the runner heals them explicitly below.
	faultLife := e.Duration + e.GraceOrDefault() + time.Minute
	defer func() {
		hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer cancel()
		if _, herr := r.Chaos.Heal(hctx, env, ""); herr != nil {
			err = errors.Join(err, fmt.Errorf("heal: %w", herr))
		}
	}()
	for _, f := range e.Faults {
		descs, ierr := r.inject(ctx, env, f, faultLife)
		rep.Faults = append(rep.Faults, descs...)
		if ierr != nil {
			rep.Result, rep.Reason = Failed, "could not inject: "+ierr.Error()
			return rep, nil
		}
		for _, d := range descs {
			r.logf("✓ injected %s\n", d)
		}
	}

	// 3. Hypothesis, while the faults are active.
	r.logf("… observing for %s (checks start after %s)\n", e.Duration, e.GraceOrDefault())
	during, err := r.observe(ctx, e, env)
	rep.Checks = append(rep.Checks, during...)
	if err != nil {
		return rep, err
	}
	r.printChecks(during)

	// 4. Heal and wait for the steady state to come back.
	r.logf("… healing\n")
	if _, err := r.Chaos.Heal(ctx, env, ""); err != nil {
		return rep, fmt.Errorf("heal: %w", err)
	}
	healed := r.now()
	recovery, recovered, err := r.untilAll(ctx, e.SteadyState, env, e.RecoveryOrDefault(), "recovery")
	rep.Checks = append(rep.Checks, recovery...)
	if err != nil {
		return rep, err
	}
	if recovered {
		rep.RecoveredAfter = r.now().Sub(healed)
		r.logf("✓ steady state again after %s\n", rep.RecoveredAfter.Round(time.Second))
	} else {
		r.printChecks(recovery)
	}

	rep.Result = Passed
	var failed []string
	for _, c := range during {
		if !c.OK {
			failed = append(failed, c.Name)
		}
	}
	switch {
	case len(failed) > 0:
		rep.Result, rep.Reason = Failed, "hypothesis not met: "+strings.Join(failed, ", ")
	case !recovered:
		rep.Result, rep.Reason = Failed, fmt.Sprintf("no steady state within %s after healing", e.RecoveryOrDefault())
	}
	return rep, nil
}

// untilAll samples the checks until all hold at the same time, or the timeout.
// It returns the last sample of every check.
func (r *Runner) untilAll(ctx context.Context, checks []Check, env string, timeout time.Duration, phase string) ([]CheckResult, bool, error) {
	deadline := r.now().Add(timeout)
	for {
		results := make([]CheckResult, len(checks))
		all := true
		for i, c := range checks {
			v, err := r.Prom.Value(ctx, c.QueryFor(env))
			res := CheckResult{Phase: phase, Name: c.Name, Samples: 1}
			switch {
			case errors.Is(err, monitor.ErrNoData):
				res.Detail = "no data"
			case err != nil:
				return nil, false, fmt.Errorf("%s check %q: %w", phase, c.Name, err)
			default:
				res.OK, res.Worst = c.Holds(v), v
				res.Detail = fmt.Sprintf("%s (want %s)", format(v), c.Threshold())
			}
			all = all && res.OK
			results[i] = res
		}
		if all || !r.now().Before(deadline) {
			return results, all, nil
		}
		if err := r.sleep(ctx, r.interval()); err != nil {
			return results, false, err
		}
	}
}

// observe samples the during checks from Grace until Duration after injection.
func (r *Runner) observe(ctx context.Context, e *Experiment, env string) ([]CheckResult, error) {
	start := r.now()
	if err := r.sleep(ctx, e.GraceOrDefault()); err != nil {
		return nil, err
	}
	results := make([]CheckResult, len(e.During))
	for i, c := range e.During {
		results[i] = CheckResult{Phase: "during", Name: c.Name, OK: !c.Eventually, Worst: math.NaN()}
	}
	for {
		for i, c := range e.During {
			v, err := r.Prom.Value(ctx, c.QueryFor(env))
			if errors.Is(err, monitor.ErrNoData) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("during check %q: %w", c.Name, err)
			}
			res := &results[i]
			res.Samples++
			if math.IsNaN(res.Worst) || worse(c, v, res.Worst) {
				res.Worst = v
			}
			if c.Eventually {
				res.OK = res.OK || c.Holds(v)
			} else {
				res.OK = res.OK && c.Holds(v)
			}
		}
		if r.now().Sub(start) >= e.Duration {
			break
		}
		if err := r.sleep(ctx, r.interval()); err != nil {
			return nil, err
		}
	}
	for i, c := range e.During {
		res := &results[i]
		switch {
		case res.Samples == 0:
			res.OK, res.Detail, res.Worst = false, "no data", 0 // NaN can't be encoded as JSON
		case c.Eventually: // for "eventually", Worst holds the best value seen
			res.Detail = fmt.Sprintf("best %s (want %s at least once)", format(res.Worst), c.Threshold())
		default:
			res.Detail = fmt.Sprintf("worst %s (want %s throughout)", format(res.Worst), c.Threshold())
		}
	}
	return results, nil
}

// worse reports whether v is further from satisfying the check than cur (for
// "eventually" checks: closer, i.e. the best value seen).
func worse(c Check, v, cur float64) bool {
	higherIsWorse := c.Below != nil
	if c.Eventually {
		higherIsWorse = !higherIsWorse
	}
	if higherIsWorse {
		return v > cur
	}
	return v < cur
}

func (r *Runner) inject(ctx context.Context, env string, f Fault, d time.Duration) ([]string, error) {
	one := func(fault chaos.Fault, err error) ([]string, error) {
		if err != nil {
			return nil, err
		}
		return []string{fault.Describe()}, nil
	}
	switch {
	case f.Latency != nil:
		l := f.Latency
		return one(r.Chaos.Latency(ctx, env, l.Node, chaos.LatencyOptions{Delay: l.Delay, Jitter: l.Jitter, Ports: l.Ports, Duration: d}))
	case f.Loss != nil:
		return one(r.Chaos.Loss(ctx, env, f.Loss.Node, f.Loss.Percent, d))
	case f.Partition != nil:
		faults, err := r.Chaos.Partition(ctx, env, f.Partition.Nodes, f.Partition.From, d)
		var out []string
		for _, x := range faults {
			out = append(out, x.Describe())
		}
		return out, err
	case f.Stress != nil:
		s := f.Stress
		mb := 0
		if s.Memory != "" {
			b, _ := spec.ParseMemory(s.Memory) // validated
			mb = int(b >> 20)
		}
		return one(r.Chaos.Stress(ctx, env, s.Node, chaos.StressOptions{CPU: s.CPU, MemoryMB: mb, Neighbor: s.Neighbor, Duration: d}))
	case f.Pause != nil:
		return one(r.Chaos.PauseNode(ctx, env, f.Pause.Node, d))
	case f.Kill != nil:
		return one(r.Chaos.KillNode(ctx, env, f.Kill.Node, d))
	}
	return nil, errors.New("empty fault")
}

func (r *Runner) printChecks(results []CheckResult) {
	for _, c := range results {
		icon := "✓"
		if !c.OK {
			icon = "✗"
		}
		r.logf("%s %-9s %s: %s\n", icon, c.Phase, c.Name, c.Detail)
	}
}

func format(v float64) string {
	switch {
	case math.IsNaN(v):
		return "NaN"
	case math.Abs(v) >= 100:
		return fmt.Sprintf("%.0f", v)
	}
	return fmt.Sprintf("%.3g", v)
}

func (r *Runner) logf(format string, args ...any) {
	if r.Out != nil {
		fmt.Fprintf(r.Out, format, args...)
	}
}

func (r *Runner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *Runner) interval() time.Duration {
	if r.Interval > 0 {
		return r.Interval
	}
	return 5 * time.Second
}

func (r *Runner) sleep(ctx context.Context, d time.Duration) error {
	if r.Sleep != nil {
		return r.Sleep(ctx, d)
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}
