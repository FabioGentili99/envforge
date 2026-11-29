package cli

import (
	"fmt"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/FabioGentili99/envforge/internal/chaos"
	"github.com/FabioGentili99/envforge/internal/executor"
	"github.com/FabioGentili99/envforge/internal/spec"
	"github.com/FabioGentili99/envforge/internal/state"
)

const defaultChaosDuration = time.Minute

func newChaosCmd(opts *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "chaos",
		Short: "Inject failures into a running environment (latency, loss, partition, stress, pause, kill)",
		Long: "Inject failures into the nodes of a running environment to see how the system\n" +
			"copes. Every fault runs in a helper container and reverts itself after --duration\n" +
			"(default 1m; 0 = until healed), or earlier with `envforge chaos heal`.\n\n" +
			"With the platform running, faults appear as annotations on the dashboards and\n" +
			"their effect in the metrics, logs and alerts. See ADR-0034.",
	}
	cmd.PersistentFlags().StringVar(&opts.env, "env", "", "environment name (default: name from the spec file)")
	cmd.AddCommand(
		newChaosLatencyCmd(opts), newChaosLossCmd(opts), newChaosPartitionCmd(opts), newChaosStressCmd(opts),
		newChaosPauseCmd(opts), newChaosKillCmd(opts),
		newChaosRestartCmd(opts), newChaosListCmd(opts), newChaosHealCmd(opts),
	)
	return cmd
}

// runChaos resolves the environment, connects to Docker and records the result in the history.
func runChaos(cmd *cobra.Command, opts *options, fn func(c *chaos.Chaos, env string) (string, error)) error {
	env, err := envName(opts)
	if err != nil {
		return err
	}
	return withExecutor(cmd, envHosts(cmd, opts, env), func(ex *executor.Executor) error {
		detail, err := fn(&chaos.Chaos{Docker: ex.Docker, Remote: ex.Remote, Out: cmd.OutOrStdout()}, env)
		if err != nil {
			return err
		}
		if detail != "" {
			if st := openState(cmd); st != nil {
				record(cmd, st, func(st *state.Store) error { return st.Chaos(env, detail) })
				st.Close()
			}
		}
		return nil
	})
}

func printInjected(cmd *cobra.Command, f chaos.Fault) string {
	when := "until healed"
	if !f.Until.IsZero() {
		when = "until " + f.Until.Local().Format("15:04:05")
	}
	cmd.Printf("✓ %s, %s\n", f.Describe(), when)
	cmd.Printf("  stop it early: envforge chaos heal %s --env %s\n", f.Target, f.Env)
	return f.Describe()
}

func addDuration(cmd *cobra.Command, d *time.Duration) {
	cmd.Flags().DurationVarP(d, "duration", "d", defaultChaosDuration, "how long the fault lasts (0 = until `envforge chaos heal`)")
}

func newChaosLatencyCmd(opts *options) *cobra.Command {
	var (
		o     chaos.LatencyOptions
		ports []int
	)
	cmd := &cobra.Command{
		Use:   "latency <node> <delay>",
		Short: "Delay every TCP response of a node",
		Long: "Delay every TCP response of a node, e.g. 200ms. Existing connections are reset\n" +
			"and reconnect through a delaying proxy. TCP only, and only the node's responses:\n" +
			"its own outgoing requests are not delayed.",
		Example: "  envforge chaos latency kafka 200ms\n  envforge chaos latency warehouse 50ms --jitter 20ms --duration 5m",
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			delay, err := time.ParseDuration(args[1])
			if err != nil {
				return fmt.Errorf("delay %q: use a duration such as 200ms", args[1])
			}
			o.Delay, o.Ports = delay, ports
			return runChaos(cmd, opts, func(c *chaos.Chaos, env string) (string, error) {
				f, err := c.Latency(cmd.Context(), env, args[0], o)
				if err != nil {
					return "", err
				}
				return printInjected(cmd, f), nil
			})
		},
	}
	cmd.Flags().DurationVar(&o.Jitter, "jitter", 0, "random variation added to or removed from the delay")
	cmd.Flags().IntSliceVar(&ports, "ports", nil, "only these ports (default: every port the node listens on)")
	addDuration(cmd, &o.Duration)
	return cmd
}

func newChaosLossCmd(opts *options) *cobra.Command {
	var d time.Duration
	cmd := &cobra.Command{
		Use:     "loss <node> <percent>",
		Short:   "Drop a share of the packets a node sends",
		Example: "  envforge chaos loss processor 10\n  envforge chaos loss kafka 30% --duration 2m",
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			pct, err := strconv.ParseFloat(strings.TrimSuffix(args[1], "%"), 64)
			if err != nil {
				return fmt.Errorf("percent %q: use a number such as 10", args[1])
			}
			return runChaos(cmd, opts, func(c *chaos.Chaos, env string) (string, error) {
				f, err := c.Loss(cmd.Context(), env, args[0], pct, d)
				if err != nil {
					return "", err
				}
				return printInjected(cmd, f), nil
			})
		},
	}
	addDuration(cmd, &d)
	return cmd
}

func newChaosPauseCmd(opts *options) *cobra.Command {
	var d time.Duration
	cmd := &cobra.Command{
		Use:   "pause <node>",
		Short: "Freeze every process of a node (it keeps its connections but doesn't answer)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runChaos(cmd, opts, func(c *chaos.Chaos, env string) (string, error) {
				f, err := c.PauseNode(cmd.Context(), env, args[0], d)
				if err != nil {
					return "", err
				}
				return printInjected(cmd, f), nil
			})
		},
	}
	addDuration(cmd, &d)
	return cmd
}

func newChaosKillCmd(opts *options) *cobra.Command {
	var d time.Duration
	cmd := &cobra.Command{
		Use:   "kill <node>",
		Short: "Kill a node (SIGKILL) and start it again after --duration",
		Long: "Kill a node with SIGKILL, like a crash or a power cut: no graceful shutdown.\n" +
			"It is started again after --duration, or stays down with --duration 0 until\n" +
			"`envforge chaos heal`.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runChaos(cmd, opts, func(c *chaos.Chaos, env string) (string, error) {
				f, err := c.KillNode(cmd.Context(), env, args[0], d)
				if err != nil {
					return "", err
				}
				return printInjected(cmd, f), nil
			})
		},
	}
	addDuration(cmd, &d)
	return cmd
}

func newChaosPartitionCmd(opts *options) *cobra.Command {
	var d time.Duration
	cmd := &cobra.Command{
		Use:   "partition <nodes> [<other-nodes>]",
		Short: "Cut two groups of nodes off from each other",
		Long: "Drop every packet between two groups of nodes, in both directions; nodes on the\n" +
			"same side still talk. Groups are comma-separated node names. Without a second\n" +
			"group, the first is cut off from every other node of the environment.",
		Example: "  envforge chaos partition processor                    # isolate the processor\n" +
			"  envforge chaos partition processor kafka,warehouse -d 2m",
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			a := splitNodes(args[0])
			var b []string
			if len(args) == 2 {
				b = splitNodes(args[1])
			}
			return runChaos(cmd, opts, func(c *chaos.Chaos, env string) (string, error) {
				faults, err := c.Partition(cmd.Context(), env, a, b, d)
				if err != nil {
					return "", err
				}
				var done []string
				for _, f := range faults {
					done = append(done, printInjected(cmd, f))
				}
				return strings.Join(done, "; "), nil
			})
		},
	}
	addDuration(cmd, &d)
	return cmd
}

func newChaosStressCmd(opts *options) *cobra.Command {
	var (
		o   chaos.StressOptions
		mem string
	)
	cmd := &cobra.Command{
		Use:   "stress <node>",
		Short: "Load a node's CPU and/or memory",
		Long: "Run CPU workers and/or allocate memory inside the node's own limits\n" +
			"(resources.cpus and resources.memory), so the node competes with the load:\n" +
			"expect CPU throttling, slower responses, swapping or an OOM kill.\n" +
			"With --neighbor, the load runs beside the node and loads the whole host instead.",
		Example: "  envforge chaos stress processor --cpu 2\n" +
			"  envforge chaos stress kafka --memory 512Mi -d 2m\n" +
			"  envforge chaos stress kafka --cpu 4 --neighbor",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if mem != "" {
				b, err := spec.ParseMemory(mem)
				if err != nil {
					return fmt.Errorf("--memory: %w", err)
				}
				o.MemoryMB = int(b >> 20)
			}
			return runChaos(cmd, opts, func(c *chaos.Chaos, env string) (string, error) {
				f, err := c.Stress(cmd.Context(), env, args[0], o)
				if err != nil {
					return "", err
				}
				return printInjected(cmd, f), nil
			})
		},
	}
	cmd.Flags().IntVar(&o.CPU, "cpu", 0, "number of busy CPU workers")
	cmd.Flags().StringVar(&mem, "memory", "", "memory to allocate and keep resident, e.g. 256Mi")
	cmd.Flags().BoolVar(&o.Neighbor, "neighbor", false, "run beside the node, outside its limits (loads the host)")
	addDuration(cmd, &o.Duration)
	return cmd
}

func splitNodes(s string) []string {
	var out []string
	for _, n := range strings.Split(s, ",") {
		if n = strings.TrimSpace(n); n != "" {
			out = append(out, n)
		}
	}
	return out
}

func newChaosRestartCmd(opts *options) *cobra.Command {
	return &cobra.Command{
		Use:   "restart <node>",
		Short: "Restart a node gracefully (SIGTERM, then start)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runChaos(cmd, opts, func(c *chaos.Chaos, env string) (string, error) {
				start := time.Now()
				if err := c.Restart(cmd.Context(), env, args[0]); err != nil {
					return "", err
				}
				cmd.Printf("✓ restarted %s/%s (%s)\n", env, args[0], time.Since(start).Round(100*time.Millisecond))
				return "restart on " + env + "/" + args[0], nil
			})
		},
	}
}

func newChaosListCmd(opts *options) *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the active faults",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			env := ""
			if !all {
				var err error
				if env, err = envName(opts); err != nil {
					return fmt.Errorf("%w (or pass --all)", err)
				}
			}
			var remote []string
			if env != "" {
				remote = envHosts(cmd, opts, env)
			}
			return withExecutor(cmd, remote, func(ex *executor.Executor) error {
				faults, err := (&chaos.Chaos{Docker: ex.Docker, Remote: ex.Remote}).List(cmd.Context(), env)
				if err != nil {
					return err
				}
				if len(faults) == 0 {
					cmd.Println("No faults.")
					return nil
				}
				w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 3, ' ', 0)
				fmt.Fprintln(w, "ENV\tNODE\tFAULT\tSTATE\tREMAINING")
				for _, f := range faults {
					state, left := "active", "until healed"
					if !f.Running {
						state, left = "reverted", "-"
					} else if !f.Until.IsZero() {
						left = time.Until(f.Until).Round(time.Second).String()
					}
					fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", f.Env, f.Target, strings.TrimSpace(f.Kind+" "+f.Spec), state, left)
				}
				return w.Flush()
			})
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "faults of every environment")
	return cmd
}

func newChaosHealCmd(opts *options) *cobra.Command {
	return &cobra.Command{
		Use:   "heal [node]",
		Short: "Revert every active fault and start nodes that are down",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			node := ""
			if len(args) == 1 {
				node = args[0]
			}
			return runChaos(cmd, opts, func(c *chaos.Chaos, env string) (string, error) {
				r, err := c.Heal(cmd.Context(), env, node)
				for _, f := range r.Reverted {
					cmd.Printf("✓ reverted %s\n", f.Describe())
				}
				for _, n := range r.Started {
					cmd.Printf("✓ started %s/%s\n", env, n)
				}
				if err != nil {
					return "", err
				}
				if len(r.Reverted) == 0 && len(r.Started) == 0 {
					cmd.Println("Nothing to heal.")
					return "", nil
				}
				return fmt.Sprintf("heal: %d fault(s) reverted, %d node(s) started", len(r.Reverted), len(r.Started)), nil
			})
		},
	}
}
