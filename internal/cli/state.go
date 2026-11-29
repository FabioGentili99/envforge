package cli

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/FabioGentili99/envforge/internal/doctor"
	"github.com/FabioGentili99/envforge/internal/executor"
	"github.com/FabioGentili99/envforge/internal/host"
	"github.com/FabioGentili99/envforge/internal/state"
)

// openState opens the state database. State is metadata only (labels are the
// ground truth, ADR-0013), so commands that change environments keep working
// without it: they print a warning and get nil.
func openState(cmd *cobra.Command) *state.Store {
	st, err := openStateStrict()
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: state not recorded: %v\n", err)
		return nil
	}
	return st
}

func openStateStrict() (*state.Store, error) {
	path, err := state.DefaultPath()
	if err != nil {
		return nil, err
	}
	return state.Open(path)
}

// record runs a state update and only warns if it fails.
func record(cmd *cobra.Command, st *state.Store, fn func(*state.Store) error) {
	if st == nil {
		return
	}
	if err := fn(st); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: state not recorded: %v\n", err)
	}
}

func newListCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List all environments: live status from Docker, history from the state database",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			st, err := openStateStrict()
			if err != nil {
				return err
			}
			defer st.Close()
			recs, err := st.Environments()
			if err != nil {
				return err
			}
			return withDocker(cmd.Context(), func(d host.Docker) error {
				live, err := (&executor.Executor{Docker: d}).Overview(cmd.Context())
				if err != nil {
					return err
				}
				rows := map[string]state.Environment{}
				for _, r := range recs {
					rows[r.Name] = r
				}
				for name := range live {
					if _, ok := rows[name]; !ok {
						rows[name] = state.Environment{Name: name}
					}
				}
				if len(rows) == 0 {
					cmd.Println("No environments yet. Create one with: envforge up -f <spec>")
					return nil
				}

				// With the platform running, show firing alerts per environment.
				firing := firingByEnv(cmd.Context())
				alertCol := func(env string) string {
					if n := firing[env]; n > 0 {
						return fmt.Sprintf("\t%d", n)
					}
					return "\t-"
				}
				header := "NAME\tSTATUS\tNODES\tVOLUMES\tCHANGED"
				if firing != nil {
					header += "\tALERTS"
				}
				w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 3, ' ', 0)
				fmt.Fprintln(w, header+"\tSPEC")
				for _, name := range sortedKeys(rows) {
					r, l := rows[name], live[name]
					if l == nil {
						l = &executor.Live{}
					}
					fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%s", name, liveStatus(r, l), nodeCount(r, l), len(l.Volumes), ago(r.UpdatedAt))
					if firing != nil {
						fmt.Fprint(w, alertCol(name))
					}
					fmt.Fprintf(w, "\t%s\n", specColumn(r))
				}
				if err := w.Flush(); err != nil {
					return err
				}
				if total := sumValues(firing); total > 0 {
					cmd.Printf("\n%d alert(s) firing: envforge alerts\n", total)
				}
				return nil
			})
		},
	}
}

// liveStatus combines live containers with the recorded status.
func liveStatus(r state.Environment, l *executor.Live) string {
	switch {
	case len(l.Nodes) > 0 && r.Status == "":
		return "running (untracked)"
	case len(l.Nodes) > 0 && l.Running() == len(l.Nodes) && len(l.Missing(r.Nodes)) == 0:
		return "running"
	case len(l.Nodes) > 0:
		return "degraded"
	case r.Status == state.StatusUp:
		return "missing" // recorded as up, but nothing exists: see doctor
	case r.Status == "":
		return "-"
	}
	return r.Status
}

// nodeCount shows running nodes out of the nodes the spec declared at `up`.
func nodeCount(r state.Environment, l *executor.Live) string {
	if len(l.Nodes) == 0 {
		return "-"
	}
	count := fmt.Sprintf("%d/%d", l.Running(), len(l.Nodes)+len(l.Missing(r.Nodes)))
	if remote := remoteCount(r.Nodes); remote > 0 {
		count += fmt.Sprintf(" +%d remote", remote)
	}
	return count
}

func specColumn(r state.Environment) string {
	if r.SpecPath == "" {
		return "-"
	}
	p := r.SpecPath
	if wd, err := os.Getwd(); err == nil {
		if rel, err := filepath.Rel(wd, p); err == nil && !strings.HasPrefix(rel, "..") {
			p = rel
		}
	}
	if state.SpecChanged(r) {
		p += " (changed since up)"
	}
	return p
}

func newHistoryCmd() *cobra.Command {
	var (
		env   string
		limit int
	)
	cmd := &cobra.Command{
		Use:   "history",
		Short: "Show the history of up/down operations",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			st, err := openStateStrict()
			if err != nil {
				return err
			}
			defer st.Close()
			events, err := st.Events(env, limit)
			if err != nil {
				return err
			}
			if len(events) == 0 {
				cmd.Println("No history yet.")
				return nil
			}
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 3, ' ', 0)
			fmt.Fprintln(w, "TIME\tENV\tEVENT\tDURATION\tDETAIL")
			for _, e := range events {
				dur := "-"
				if e.Duration > 0 {
					dur = e.Duration.Round(100 * time.Millisecond).String()
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", e.At.Local().Format("2006-01-02 15:04:05"), e.Env, e.Kind, dur, dash(e.Detail))
			}
			return w.Flush()
		},
	}
	cmd.Flags().StringVar(&env, "env", "", "only this environment")
	cmd.Flags().IntVarP(&limit, "limit", "n", 20, "number of events to show (0 = all)")
	return cmd
}

func newDoctorCmd() *cobra.Command {
	var o doctor.Options
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check the setup and reconcile recorded state with Docker",
		Long: "Check that Docker and buildx work, and compare envforge's state database\n" +
			"with the containers, networks, volumes and images that actually exist.\n\n" +
			"--fix applies safe fixes: adopt untracked environments, remove leftovers of\n" +
			"environments that are down or failed, correct stale records, remove orphan\n" +
			"networks. Deleting data needs an extra flag: --volumes, --images.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if (o.Volumes || o.Images) && !o.Fix {
				return fmt.Errorf("--volumes and --images only apply together with --fix")
			}
			st, err := openStateStrict()
			if err != nil {
				return err
			}
			defer st.Close()

			d, err := host.NewLocal(cmd.Context())
			if err != nil {
				cmd.Printf("✗ docker: %v\n", err)
				return fmt.Errorf("docker is not reachable")
			}
			defer d.Close()

			findings, err := (&doctor.Doctor{Docker: d, State: st}).Run(cmd.Context(), o)
			if err != nil {
				return err
			}
			return printFindings(cmd, append(findings, hostFindings(cmd)...), o)
		},
	}
	cmd.Flags().BoolVar(&o.Fix, "fix", false, "apply safe fixes")
	cmd.Flags().BoolVar(&o.Volumes, "volumes", false, "with --fix: also delete kept volumes of environments that are down")
	cmd.Flags().BoolVar(&o.Images, "images", false, "with --fix: also delete built images of environments that are down")
	return cmd
}

// hostFindings checks that every registered remote host answers over ssh.
func hostFindings(cmd *cobra.Command) []doctor.Finding {
	reg, err := loadHosts()
	if err != nil {
		return []doctor.Finding{{Level: doctor.Fail, Subject: "hosts", Message: err.Error()}}
	}
	var out []doctor.Finding
	for _, h := range reg.Hosts {
		ctx, cancel := context.WithTimeout(cmd.Context(), 20*time.Second)
		conn, err := host.ConnectRemote(ctx, h)
		cancel()
		subject := "host " + h.Name
		if err != nil {
			out = append(out, doctor.Finding{Level: doctor.Warn, Subject: subject, Message: "not reachable: " + lastLine(err.Error())})
			continue
		}
		msg := "reachable via " + conn.Target
		if conn.Target != h.SSH[0] {
			msg += fmt.Sprintf(" (the preferred %s did not answer)", h.SSH[0])
		}
		_ = conn.Close()
		out = append(out, doctor.Finding{Level: doctor.OK, Subject: subject, Message: msg})
	}
	return out
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

func printFindings(cmd *cobra.Command, findings []doctor.Finding, o doctor.Options) error {
	icons := map[doctor.Level]string{doctor.OK: "✓", doctor.Info: "i", doctor.Warn: "!", doctor.Fail: "✗"}
	problems, fixable := 0, map[string]bool{}
	for _, f := range findings {
		line := fmt.Sprintf("%s %-14s %s", icons[f.Level], f.Subject, f.Message)
		switch {
		case f.Outcome != "":
			line += "  → " + f.Outcome
		case f.Fix != nil:
			flag := "--fix"
			if f.NeedsFlag != "" {
				flag += " --" + f.NeedsFlag
			}
			line += "  (" + flag + ")"
			fixable[flag] = true
		}
		cmd.Println(line)
		if f.Level >= doctor.Warn && f.Outcome != "fixed" {
			problems++
		}
	}
	cmd.Println()
	switch {
	case problems == 0:
		cmd.Println("No problems found.")
	case len(fixable) > 0 && !o.Fix:
		cmd.Printf("%d problem(s) found. Apply the suggested fixes with the flags shown above.\n", problems)
	default:
		cmd.Printf("%d problem(s) need attention.\n", problems)
	}
	for _, f := range findings {
		if f.Level == doctor.Fail {
			return fmt.Errorf("doctor found failures")
		}
	}
	return nil
}

func ago(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

func sortedKeys[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
}
