// Package experiment runs chaos experiments described in YAML (ADR-0036):
// check the steady state, inject faults, verify a hypothesis while they are
// active, heal, and measure how long the system takes to recover.
package experiment

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/FabioGentili99/envforge/internal/spec"
)

// Kind is the value of `kind:` in an experiment file.
const Kind = "Experiment"

// Defaults for optional fields.
const (
	DefaultSteadyTimeout = 60 * time.Second
	DefaultGrace         = 15 * time.Second
	DefaultRecovery      = 2 * time.Minute
)

// Experiment is an experiment file.
type Experiment struct {
	APIVersion  string `yaml:"apiVersion"`
	Kind        string `yaml:"kind"`
	Name        string `yaml:"name"`
	Description string `yaml:"description,omitempty"`
	// Env is the environment to run against; the CLI's --env or -f wins.
	Env string `yaml:"env,omitempty"`

	// SteadyState must hold before the faults (within SteadyTimeout) and again
	// after healing (within Recovery.Within).
	SteadyState   []Check       `yaml:"steadyState"`
	SteadyTimeout time.Duration `yaml:"steadyTimeout,omitempty"`

	// Faults are injected together and last Duration.
	Faults   []Fault       `yaml:"faults"`
	Duration time.Duration `yaml:"duration"`

	// During is the hypothesis: checks evaluated while the faults are active,
	// starting Grace after injection (metrics need a moment to react).
	During []Check       `yaml:"during,omitempty"`
	Grace  time.Duration `yaml:"grace,omitempty"`

	Recovery Recovery `yaml:"recovery,omitempty"`
}

// Check is a PromQL query compared with a threshold. $env is replaced by the
// environment name. The query must return a single number.
type Check struct {
	Name  string   `yaml:"name"`
	Query string   `yaml:"query"`
	Below *float64 `yaml:"below,omitempty"`
	Above *float64 `yaml:"above,omitempty"`
	// Eventually: during the faults, the check must hold at least once
	// (e.g. "the lag grows above 100"), instead of at every sample.
	Eventually bool `yaml:"eventually,omitempty"`
}

// Recovery bounds the time to return to the steady state after healing.
type Recovery struct {
	Within time.Duration `yaml:"within,omitempty"`
}

// Fault is one fault; exactly one field is set.
type Fault struct {
	Latency   *LatencyFault   `yaml:"latency,omitempty"`
	Loss      *LossFault      `yaml:"loss,omitempty"`
	Partition *PartitionFault `yaml:"partition,omitempty"`
	Stress    *StressFault    `yaml:"stress,omitempty"`
	Pause     *NodeFault      `yaml:"pause,omitempty"`
	Kill      *NodeFault      `yaml:"kill,omitempty"`
}

// LatencyFault delays a node's TCP responses (envforge chaos latency).
type LatencyFault struct {
	Node   string        `yaml:"node"`
	Delay  time.Duration `yaml:"delay"`
	Jitter time.Duration `yaml:"jitter,omitempty"`
	Ports  []int         `yaml:"ports,omitempty"`
}

// LossFault drops a share of the packets a node sends (envforge chaos loss).
type LossFault struct {
	Node    string  `yaml:"node"`
	Percent float64 `yaml:"percent"`
}

// PartitionFault cuts Nodes off from From, or from every other node (envforge chaos partition).
type PartitionFault struct {
	Nodes []string `yaml:"nodes"`
	From  []string `yaml:"from,omitempty"` // default: every other node
}

// StressFault loads a node's CPU and/or memory (envforge chaos stress).
type StressFault struct {
	Node     string `yaml:"node"`
	CPU      int    `yaml:"cpu,omitempty"`
	Memory   string `yaml:"memory,omitempty"`
	Neighbor bool   `yaml:"neighbor,omitempty"`
}

// NodeFault targets a whole node: pause or kill.
type NodeFault struct {
	Node string `yaml:"node"`
}

// Load reads and validates an experiment file.
func Load(path string) (*Experiment, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(data)
}

// Parse decodes (strictly: unknown fields are errors) and validates an experiment.
func Parse(data []byte) (*Experiment, error) {
	var e Experiment
	if err := yaml.UnmarshalWithOptions(data, &e, yaml.Strict()); err != nil {
		return nil, fmt.Errorf("invalid YAML:\n%s", yaml.FormatError(err, false, true))
	}
	if err := e.Validate(); err != nil {
		return nil, err
	}
	return &e, nil
}

// Validate reports every problem at once.
func (e *Experiment) Validate() error {
	var errs []string
	add := func(format string, args ...any) { errs = append(errs, fmt.Sprintf(format, args...)) }
	if e.APIVersion != spec.APIVersion {
		add("apiVersion must be %q", spec.APIVersion)
	}
	if e.Kind != Kind {
		add("kind must be %q", Kind)
	}
	if e.Name == "" {
		add("name is required")
	}
	if len(e.SteadyState) == 0 {
		add("steadyState needs at least one check: without it there is nothing to compare against")
	}
	if len(e.Faults) == 0 {
		add("faults needs at least one fault")
	}
	if e.Duration <= 0 {
		add("duration must be positive, e.g. 60s")
	}
	if e.Grace < 0 || e.SteadyTimeout < 0 || e.Recovery.Within < 0 {
		add("durations must not be negative")
	}
	if len(e.During) > 0 && e.Duration > 0 && e.GraceOrDefault() >= e.Duration {
		add("grace (%s) must be shorter than duration (%s), or no during check is ever evaluated", e.GraceOrDefault(), e.Duration)
	}
	for i, c := range e.SteadyState {
		checkCheck(add, fmt.Sprintf("steadyState[%d]", i), c, false)
	}
	for i, c := range e.During {
		checkCheck(add, fmt.Sprintf("during[%d]", i), c, true)
	}
	for i, f := range e.Faults {
		if err := f.validate(); err != nil {
			add("faults[%d]: %v", i, err)
		}
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "\n"))
	}
	return nil
}

func checkCheck(add func(string, ...any), where string, c Check, during bool) {
	if c.Name == "" {
		add("%s: name is required", where)
	}
	if c.Query == "" {
		add("%s: query is required", where)
	}
	if (c.Below == nil) == (c.Above == nil) {
		add("%s: set exactly one of below or above", where)
	}
	if c.Eventually && !during {
		add("%s: eventually only applies to during checks", where)
	}
}

func (f Fault) validate() error {
	set := 0
	for _, p := range []bool{f.Latency != nil, f.Loss != nil, f.Partition != nil, f.Stress != nil, f.Pause != nil, f.Kill != nil} {
		if p {
			set++
		}
	}
	if set != 1 {
		return errors.New("set exactly one of latency, loss, partition, stress, pause, kill")
	}
	switch {
	case f.Latency != nil && (f.Latency.Node == "" || f.Latency.Delay <= 0):
		return errors.New("latency needs a node and a positive delay")
	case f.Loss != nil && (f.Loss.Node == "" || f.Loss.Percent <= 0 || f.Loss.Percent > 100):
		return errors.New("loss needs a node and a percent between 0 and 100")
	case f.Partition != nil && len(f.Partition.Nodes) == 0:
		return errors.New("partition needs nodes")
	case f.Stress != nil && (f.Stress.Node == "" || (f.Stress.CPU <= 0 && f.Stress.Memory == "")):
		return errors.New("stress needs a node and cpu and/or memory")
	case f.Pause != nil && f.Pause.Node == "", f.Kill != nil && f.Kill.Node == "":
		return errors.New("needs a node")
	}
	if f.Stress != nil && f.Stress.Memory != "" {
		if _, err := spec.ParseMemory(f.Stress.Memory); err != nil {
			return fmt.Errorf("stress.memory: %w", err)
		}
	}
	return nil
}

// GraceOrDefault is the time between injecting the faults and the first check.
func (e *Experiment) GraceOrDefault() time.Duration { return or(e.Grace, DefaultGrace) }

// SteadyTimeoutOrDefault bounds the wait for the steady state before the faults.
func (e *Experiment) SteadyTimeoutOrDefault() time.Duration {
	return or(e.SteadyTimeout, DefaultSteadyTimeout)
}

// RecoveryOrDefault bounds the wait for the steady state after healing.
func (e *Experiment) RecoveryOrDefault() time.Duration { return or(e.Recovery.Within, DefaultRecovery) }

func or(d, def time.Duration) time.Duration {
	if d == 0 {
		return def
	}
	return d
}

// Holds reports whether a value satisfies the check's threshold.
func (c Check) Holds(v float64) bool {
	if c.Below != nil {
		return v < *c.Below
	}
	return v > *c.Above
}

// Threshold describes the condition, e.g. "< 1000".
func (c Check) Threshold() string {
	if c.Below != nil {
		return fmt.Sprintf("< %g", *c.Below)
	}
	return fmt.Sprintf("> %g", *c.Above)
}

// QueryFor substitutes $env.
func (c Check) QueryFor(env string) string { return strings.ReplaceAll(c.Query, "$env", env) }
