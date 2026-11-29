package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/FabioGentili99/envforge/internal/chaos"
	"github.com/FabioGentili99/envforge/internal/executor"
	"github.com/FabioGentili99/envforge/internal/experiment"
	"github.com/FabioGentili99/envforge/internal/monitor"
	"github.com/FabioGentili99/envforge/internal/platform"
	"github.com/FabioGentili99/envforge/internal/state"
)

func newExperimentCmd(opts *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "experiment",
		Short: "Run chaos experiments described in YAML",
		Long: "An experiment file states a hypothesis about a running environment:\n" +
			"  steadyState  PromQL checks that hold when the system is healthy,\n" +
			"  faults       what to break, for how long,\n" +
			"  during       what must (or must eventually) hold while it is broken,\n" +
			"  recovery     how soon the steady state must return after healing.\n\n" +
			"`run` checks the steady state, injects the faults, samples the checks, heals,\n" +
			"measures the recovery and prints a report (exit code 1 unless it passed).\n" +
			"Needs the platform (envforge platform up). See ADR-0036.",
	}
	cmd.PersistentFlags().StringVar(&opts.env, "env", "", "environment name (default: from -f, or the experiment's env)")
	cmd.AddCommand(newExperimentRunCmd(opts), newExperimentValidateCmd())
	return cmd
}

func newExperimentValidateCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "validate <file>",
		Short: "Check an experiment file without running it",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := experiment.Load(args[0])
			if err != nil {
				return fmt.Errorf("%s: %w", args[0], err)
			}
			cmd.Printf("✓ %s is valid (experiment %q: %d steady-state check(s), %d fault(s) for %s, %d during check(s))\n",
				args[0], e.Name, len(e.SteadyState), len(e.Faults), e.Duration, len(e.During))
			return nil
		},
	}
}

func newExperimentRunCmd(opts *options) *cobra.Command {
	return &cobra.Command{
		Use:     "run <file>",
		Short:   "Run an experiment and report whether its hypothesis held",
		Example: "  envforge experiment run -f examples/etl-pipeline/envforge.yaml examples/etl-pipeline/experiments/kafka-latency.yaml",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := experiment.Load(args[0])
			if err != nil {
				return fmt.Errorf("%s: %w", args[0], err)
			}
			env := opts.env
			if env == "" && e.Env != "" && !cmd.Flags().Changed("file") {
				env = e.Env
			}
			if env == "" {
				if env, err = envName(opts); err != nil {
					return err
				}
			}
			prom := &monitor.Prometheus{URL: platform.PrometheusURL}
			if _, err := prom.Value(cmd.Context(), "vector(1)"); err != nil {
				return fmt.Errorf("%w (experiments need the platform: envforge platform up)", err)
			}
			return withExecutor(cmd, envHosts(cmd, opts, env), func(ex *executor.Executor) error {
				r := &experiment.Runner{Prom: prom, Chaos: &chaos.Chaos{Docker: ex.Docker, Remote: ex.Remote}, Out: cmd.OutOrStdout()}
				rep, runErr := r.Run(cmd.Context(), e, env)
				if rep != nil && rep.Result != "" {
					printReport(cmd, rep)
					saveReport(cmd, rep)
				}
				if runErr != nil {
					return runErr
				}
				if rep.Result != experiment.Passed {
					return fmt.Errorf("experiment %s %s", rep.Experiment, rep.Result)
				}
				return nil
			})
		},
	}
}

func printReport(cmd *cobra.Command, rep *experiment.Report) {
	cmd.Println()
	verdict := map[string]string{experiment.Passed: "PASSED", experiment.Failed: "FAILED", experiment.Aborted: "ABORTED"}[rep.Result]
	cmd.Printf("%s  %s on %s (%s)\n", verdict, rep.Experiment, rep.Env, rep.Finished.Sub(rep.Started).Round(time.Second))
	if rep.Reason != "" {
		cmd.Printf("  %s\n", rep.Reason)
	}
}

// saveReport writes the report to <ENVFORGE_HOME>/experiments and records it in the history.
func saveReport(cmd *cobra.Command, rep *experiment.Report) {
	if st := openState(cmd); st != nil {
		record(cmd, st, func(st *state.Store) error {
			return st.Experiment(rep.Env, rep.Finished.Sub(rep.Started), rep.Summary())
		})
		st.Close()
	}
	home, err := state.Home()
	if err != nil {
		return
	}
	dir := filepath.Join(home, "experiments")
	path := filepath.Join(dir, fmt.Sprintf("%s-%s.json", rep.Experiment, rep.Started.Format("20060102-150405")))
	data, err := json.MarshalIndent(rep, "", "  ")
	if err == nil {
		err = os.MkdirAll(dir, 0o755)
	}
	if err == nil {
		err = os.WriteFile(path, append(data, '\n'), 0o644)
	}
	if err != nil {
		cmd.PrintErrf("warning: report not saved: %v\n", err)
		return
	}
	cmd.Printf("  report: %s\n", path)
}
