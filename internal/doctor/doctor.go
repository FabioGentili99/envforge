// Package doctor checks envforge's environment and reconciles the recorded
// state with what Docker actually holds (ADR-0027).
package doctor

import (
	"context"
	"fmt"
	"maps"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/moby/moby/client"

	"github.com/FabioGentili99/envforge/internal/executor"
	"github.com/FabioGentili99/envforge/internal/host"
	"github.com/FabioGentili99/envforge/internal/network"
	"github.com/FabioGentili99/envforge/internal/state"
)

// Level is the severity of a finding.
type Level int

// Levels, from fine to failed.
const (
	OK Level = iota
	Info
	Warn
	Fail
)

// Finding is one result of a check, optionally with a fix.
type Finding struct {
	Level   Level
	Subject string // e.g. "docker", "env etl"
	Message string
	// Fix repairs the problem. nil means there is nothing to fix.
	Fix func(ctx context.Context) error
	// NeedsFlag names the extra flag required besides --fix ("volumes",
	// "images"), for fixes that delete data.
	NeedsFlag string
	// Result of applying Fix: "" (not applied), "fixed" or an error message.
	Outcome string
}

// Options controls which fixes are applied.
type Options struct {
	Fix     bool // apply safe fixes
	Volumes bool // with Fix: also delete kept volumes of environments that are down
	Images  bool // with Fix: also delete built images of environments that are down
}

// Doctor runs the checks.
type Doctor struct {
	Docker host.Docker
	State  *state.Store
	// CheckTools verifies external tools; nil uses the docker CLI and buildx.
	CheckTools func(ctx context.Context) []Finding
}

// Run performs every check, applies the fixes allowed by opts, and returns the findings.
func (d *Doctor) Run(ctx context.Context, opts Options) ([]Finding, error) {
	var out []Finding

	ping, err := d.Docker.Ping(ctx, client.PingOptions{})
	if err != nil {
		return append(out, Finding{Level: Fail, Subject: "docker", Message: "daemon not reachable: " + err.Error()}), nil
	}
	out = append(out, Finding{Level: OK, Subject: "docker", Message: fmt.Sprintf("daemon reachable (API %s, %s)", ping.APIVersion, ping.OSType)})
	if apiBelow(ping.APIVersion, 1, 52) {
		out = append(out, Finding{Level: Info, Subject: "docker", Message: "engine API older than 1.52: health is read from status text; updating Docker is recommended"})
	}

	tools := d.CheckTools
	if tools == nil {
		tools = checkDockerCLI
	}
	out = append(out, tools(ctx)...)

	envFindings, err := d.environments(ctx)
	if err != nil {
		return out, err
	}
	out = append(out, envFindings...)

	if opts.Fix {
		for i := range out {
			f := &out[i]
			if f.Fix == nil || (f.NeedsFlag == "volumes" && !opts.Volumes) || (f.NeedsFlag == "images" && !opts.Images) {
				continue
			}
			if err := f.Fix(ctx); err != nil {
				f.Outcome = "fix failed: " + err.Error()
			} else {
				f.Outcome = "fixed"
			}
		}
	}
	return out, nil
}

// environments compares the recorded state with the live resources of every environment.
func (d *Doctor) environments(ctx context.Context) ([]Finding, error) {
	ex := &executor.Executor{Docker: d.Docker}
	live, err := ex.Overview(ctx)
	if err != nil {
		return nil, err
	}
	recs, err := d.State.Environments()
	if err != nil {
		return nil, fmt.Errorf("read state: %w", err)
	}
	recorded := map[string]state.Environment{}
	names := map[string]bool{}
	for _, r := range recs {
		recorded[r.Name] = r
		names[r.Name] = true
	}
	for name := range live {
		names[name] = true
	}

	var out []Finding
	for _, env := range slices.Sorted(maps.Keys(names)) {
		out = append(out, d.checkEnv(ex, env, recorded, live[env])...)
	}
	if len(names) == 0 {
		out = append(out, Finding{Level: OK, Subject: "environments", Message: "none recorded or running"})
	}
	return out, nil
}

func (d *Doctor) checkEnv(ex *executor.Executor, env string, recorded map[string]state.Environment, l *executor.Live) []Finding {
	if l == nil {
		l = &executor.Live{Env: env}
	}
	rec, known := recorded[env]
	subject := "env " + env
	var out []Finding
	add := func(f Finding) { f.Subject = subject; out = append(out, f) }

	removeLeftovers := func(ctx context.Context) error {
		if err := ex.Down(ctx, env, executor.DownOptions{}); err != nil {
			return err
		}
		return d.State.Reconcile(env, state.StatusDown, "doctor removed leftover containers")
	}

	switch {
	case len(l.Nodes) > 0 && !known:
		add(Finding{Level: Warn,
			Message: fmt.Sprintf("%d container(s) exist but envforge has no record (state reset or created elsewhere)", len(l.Nodes)),
			Fix: func(context.Context) error {
				return d.State.Reconcile(env, state.StatusUp, fmt.Sprintf("adopted %d existing container(s)", len(l.Nodes)))
			}})
	case len(l.Nodes) > 0 && (rec.Status == state.StatusDown || rec.Status == state.StatusFailed):
		add(Finding{Level: Warn,
			Message: fmt.Sprintf("%d leftover container(s) although the last operation was %q", len(l.Nodes), rec.Status),
			Fix:     removeLeftovers})
	case len(l.Nodes) > 0 && rec.Status == state.StatusStarting:
		add(Finding{Level: Info, Message: "up is in progress or was interrupted; re-run `envforge doctor` later, or `envforge down`"})
	case len(l.Nodes) > 0:
		missing := l.Missing(rec.Nodes)
		total := len(l.Nodes) + len(missing)
		bad := l.NotRunning()
		for _, m := range missing {
			bad = append(bad, m+" (container missing)")
		}
		if len(bad) > 0 {
			add(Finding{Level: Warn, Message: fmt.Sprintf("%d/%d nodes running; not running: %s (see `envforge logs`, or `down` and `up` to recreate)",
				l.Running(), total, strings.Join(bad, ", "))})
		} else {
			add(Finding{Level: OK, Message: fmt.Sprintf("up, %d/%d nodes running", l.Running(), total)})
		}
		if state.SpecChanged(rec) {
			add(Finding{Level: Info, Message: fmt.Sprintf("%s changed since `up`; run `down` and `up` to apply it", rec.SpecPath)})
		}
	case known && rec.Status == state.StatusUp:
		add(Finding{Level: Warn, Message: "recorded as up, but no containers exist",
			Fix: func(context.Context) error {
				return d.State.Reconcile(env, state.StatusDown, "no containers found")
			}})
	}

	active := len(l.Nodes) > 0 || rec.Status == state.StatusStarting
	if !active && len(l.Networks) > 0 {
		add(Finding{Level: Warn, Message: "orphan network without containers",
			Fix: func(ctx context.Context) error {
				_, err := network.Remove(ctx, d.Docker, env)
				return err
			}})
	}
	if !active && len(l.Volumes) > 0 {
		add(Finding{Level: Info, NeedsFlag: "volumes",
			Message: fmt.Sprintf("%d kept volume(s) with data: %s", len(l.Volumes), strings.Join(l.Volumes, ", ")),
			Fix: func(ctx context.Context) error {
				return (&executor.Executor{Docker: d.Docker}).Down(ctx, env, executor.DownOptions{RemoveVolumes: true})
			}})
	}
	if !active && len(l.Images) > 0 {
		imgs := l.Images
		add(Finding{Level: Info, NeedsFlag: "images",
			Message: fmt.Sprintf("%d built image(s), %s", len(imgs), humanBytes(l.ImageBytes)),
			Fix: func(ctx context.Context) error {
				for _, img := range imgs {
					if _, err := d.Docker.ImageRemove(ctx, img.ID, client.ImageRemoveOptions{}); err != nil {
						return err
					}
				}
				return nil
			}})
	}
	return out
}

// checkDockerCLI verifies the tools used by `build` and `exec`.
func checkDockerCLI(ctx context.Context) []Finding {
	if _, err := exec.LookPath("docker"); err != nil {
		return []Finding{{Level: Warn, Subject: "docker CLI", Message: "not found on PATH: `envforge build`, `exec` and build nodes need it"}}
	}
	outp, err := exec.CommandContext(ctx, "docker", "buildx", "version").Output()
	if err != nil {
		return []Finding{{Level: Warn, Subject: "docker CLI", Message: "buildx not available: build nodes need it"}}
	}
	version := "available"
	if fields := strings.Fields(string(outp)); len(fields) >= 2 {
		version = fields[1] // "github.com/docker/buildx v0.12.1 <sha>"
	}
	return []Finding{{Level: OK, Subject: "docker CLI", Message: "buildx " + version}}
}

// apiBelow reports whether an API version like "1.44" is below major.minor.
func apiBelow(v string, major, minor int) bool {
	majStr, minStr, ok := strings.Cut(v, ".")
	if !ok {
		return false
	}
	a, err1 := strconv.Atoi(majStr)
	b, err2 := strconv.Atoi(minStr)
	if err1 != nil || err2 != nil {
		return false
	}
	return a < major || (a == major && b < minor)
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
