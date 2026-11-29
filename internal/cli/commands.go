package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/FabioGentili99/envforge/internal/executor"
	"github.com/FabioGentili99/envforge/internal/host"
	"github.com/FabioGentili99/envforge/internal/monitor"
	"github.com/FabioGentili99/envforge/internal/placement"
	"github.com/FabioGentili99/envforge/internal/planner"
	"github.com/FabioGentili99/envforge/internal/platform"
	"github.com/FabioGentili99/envforge/internal/spec"
	"github.com/FabioGentili99/envforge/internal/state"
	"github.com/FabioGentili99/envforge/internal/version"
)

func newValidateCmd(opts *options) *cobra.Command {
	return &cobra.Command{
		Use:   "validate",
		Short: "Check the environment spec for errors",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := loadSpec(opts)
			if err != nil {
				return err
			}
			cmd.Printf("✓ %s is valid (environment %q, %d nodes)\n", opts.file, s.Name, len(s.Nodes))
			return nil
		},
	}
}

func newPlanCmd(opts *options) *cobra.Command {
	return &cobra.Command{
		Use:   "plan",
		Short: "Show what 'up' would do, without changing anything",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := loadSpec(opts)
			if err != nil {
				return err
			}
			p, err := planner.New(s)
			if err != nil {
				return err
			}
			p.Render(cmd.OutOrStdout())
			if len(placement.RemoteHosts(s)) == 0 {
				return nil
			}
			cmd.Println("\nHosts:")
			capacity := remoteCapacity(cmd, s)
			for _, u := range placement.Usages(s, capacity) {
				switch {
				case u.Host == spec.LocalHost:
					cmd.Printf("    %-8s %d node(s), %s of memory declared\n", u.Host, len(u.Nodes), placement.MiB(u.Declared))
				case u.Capacity == 0:
					cmd.Printf("  ? %-8s %d node(s), %s declared; memory budget not checked (host not reachable)\n", u.Host, len(u.Nodes), placement.MiB(u.Declared))
				default:
					icon := "✓"
					if !u.Fits() {
						icon = "✗"
					}
					cmd.Printf("  %s %-8s %d node(s), %s of %s available for nodes\n", icon, u.Host, len(u.Nodes), placement.MiB(u.Declared), placement.MiB(u.Capacity))
				}
			}
			return placement.Budget(s, capacity)
		},
	}
}

// remoteCapacity connects to the remote hosts the spec uses and returns the
// memory available for nodes on each (total minus reserve). Unreachable hosts
// are reported and left out.
func remoteCapacity(cmd *cobra.Command, s *spec.Spec) map[string]int64 {
	reg, err := loadHosts()
	if err != nil {
		return nil
	}
	hosts := placement.RemoteHosts(s)
	capacity := make(map[string]int64, len(hosts))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, name := range hosts {
		h, ok := reg.Get(name)
		if !ok {
			continue
		}
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
			defer cancel()
			conn, err := host.ConnectRemote(ctx, h)
			if err != nil {
				cmd.PrintErrf("warning: %v\n", err)
				return
			}
			defer conn.Close()
			f, err := host.GetFacts(ctx, conn)
			if err != nil {
				cmd.PrintErrf("warning: host %s: %v\n", name, err)
				return
			}
			reserve, _ := spec.ParseMemory(h.ReserveOrDefault())
			mu.Lock()
			capacity[name] = max(f.Memory-reserve, 1)
			mu.Unlock()
		})
	}
	wg.Wait()
	return capacity
}

func newBuildCmd(opts *options) *cobra.Command {
	return &cobra.Command{
		Use:   "build [node...]",
		Short: "Build the images of build nodes, showing the full build output",
		Long: "Build the images of nodes that use 'build:' without starting anything.\n" +
			"'up' builds too, but only shows the output when a build fails.",
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := loadSpec(opts)
			if err != nil {
				return err
			}
			var targets []spec.Node
			for _, n := range s.Nodes {
				if n.Build != nil && (len(args) == 0 || slices.Contains(args, n.Name)) {
					targets = append(targets, n)
				}
			}
			for _, a := range args {
				if !slices.ContainsFunc(targets, func(n spec.Node) bool { return n.Name == a }) {
					return fmt.Errorf("%q is not a build node of environment %q", a, s.Name)
				}
			}
			if len(targets) == 0 {
				cmd.Println("No build nodes in this environment.")
				return nil
			}
			var remote []string
			for _, n := range targets {
				if n.Remote() && !slices.Contains(remote, n.Host) {
					remote = append(remote, n.Host)
				}
			}
			return withExecutor(cmd, remote, func(ex *executor.Executor) error {
				for _, n := range targets {
					b, err := ex.BuilderFor(n.HostName())
					if err != nil {
						return err
					}
					where := ""
					if n.Remote() {
						where = " on " + n.Host
					}
					cmd.Printf("==> Building %s from %s%s\n", n.Name, executor.BuildSource(s, n), where)
					if err := b.Build(cmd.Context(), executor.BuildRequest(s, n), cmd.OutOrStdout()); err != nil {
						return fmt.Errorf("build node %s: %w", n.Name, err)
					}
					cmd.Printf("==> ✓ %s%s\n\n", spec.BuiltImage(s.Name, n.Name), where)
				}
				return nil
			})
		},
	}
}

func newUpCmd(opts *options) *cobra.Command {
	var (
		keep    bool
		timeout time.Duration
	)
	cmd := &cobra.Command{
		Use:   "up",
		Short: "Create and start the environment",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := loadSpec(opts)
			if err != nil {
				return err
			}
			if len(placement.RemoteHosts(s)) > 0 {
				if err := placement.Budget(s, remoteCapacity(cmd, s)); err != nil {
					return err
				}
			}
			if err := runUp(cmd, s, opts.file, upOptions{keep: keep, timeout: timeout}); err != nil {
				return err
			}
			cmd.Printf("\nEnvironment %q is up. Next:\n", s.Name)
			cmd.Printf("  envforge status -f %s\n", opts.file)
			cmd.Printf("  envforge logs -f %s --follow\n", opts.file)
			attachScraper(cmd, s.Name)
			if platformRunning(cmd) {
				cmd.Printf("  metrics:  %s\n", platform.DashboardURL(s.Name))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&keep, "keep-on-failure", false, "don't roll back if creation fails (for debugging)")
	cmd.Flags().DurationVar(&timeout, "timeout", executor.DefaultStartTimeout, "maximum time for all nodes to become ready")
	return cmd
}

func newDownCmd(opts *options) *cobra.Command {
	var do executor.DownOptions
	cmd := &cobra.Command{
		Use:   "down",
		Short: "Stop and remove the environment (named volumes are kept)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			env, err := envName(opts)
			if err != nil {
				return err
			}
			return runDown(cmd, env, envHosts(cmd, opts, env), do)
		},
	}
	addEnvFlag(cmd, opts)
	cmd.Flags().BoolVar(&do.RemoveVolumes, "volumes", false, "also delete named volumes and their data")
	return cmd
}

func newStatusCmd(opts *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show the live state of the environment's nodes",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			env, err := envName(opts)
			if err != nil {
				return err
			}
			remote := envHosts(cmd, opts, env)
			return withExecutor(cmd, remote, func(ex *executor.Executor) error {
				nodes, err := ex.Status(cmd.Context(), env)
				if err != nil {
					return err
				}
				if len(nodes) == 0 {
					cmd.Printf("Environment %q is not running.\n", env)
					return nil
				}
				w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 3, ' ', 0)
				hostCol := func(n executor.NodeStatus) string { return "" }
				header := "NODE\tSTATE\tHEALTH\tSTATUS\tPORTS\tIMAGE"
				if len(remote) > 0 {
					header = "NODE\tHOST\tSTATE\tHEALTH\tSTATUS\tPORTS\tIMAGE"
					hostCol = func(n executor.NodeStatus) string { return n.Host + "\t" }
				}
				fmt.Fprintln(w, header)
				for _, n := range nodes {
					fmt.Fprintf(w, "%s\t%s%s\t%s\t%s\t%s\t%s\n", n.Node, hostCol(n), n.State, dash(n.Health), n.Status, dash(n.Ports), n.Image)
				}
				if err := w.Flush(); err != nil {
					return err
				}
				if n := firingByEnv(cmd.Context())[env]; n > 0 {
					cmd.Printf("\n%d alert(s) firing: envforge alerts --env %s\n", n, env)
				}
				return nil
			})
		},
	}
	addEnvFlag(cmd, opts)
	return cmd
}

func newLogsCmd(opts *options) *cobra.Command {
	var (
		lo      executor.LogsOptions
		history bool
		since   time.Duration
	)
	cmd := &cobra.Command{
		Use:   "logs [node...]",
		Short: "Show the logs of the environment's nodes",
		Long: "Show the logs of the environment's nodes, read from Docker.\n\n" +
			"With the platform running (envforge platform up), logs are also kept in Loki:\n" +
			"for an environment that is not running, or with --history, they are read\n" +
			"from there, so logs of removed or recreated environments stay available.",
		Example: "  envforge logs                 # all nodes\n" +
			"  envforge logs db --follow     # stream one node\n" +
			"  envforge logs --tail 20 api worker\n" +
			"  envforge logs --env etl --since 24h processor   # after envforge down",
		RunE: func(cmd *cobra.Command, args []string) error {
			if history && lo.Follow {
				return fmt.Errorf("--follow reads live logs from Docker and can't be combined with --history")
			}
			env, err := envName(opts)
			if err != nil {
				return err
			}
			lo.Nodes = args
			hq := historyQuery{env: env, nodes: args, since: since, tail: lo.Tail}
			if history {
				return printHistory(cmd, hq)
			}
			return withExecutor(cmd, envHosts(cmd, opts, env), func(ex *executor.Executor) error {
				err := ex.Logs(cmd.Context(), env, lo, cmd.OutOrStdout())
				switch {
				case errors.Is(err, context.Canceled):
					return nil // Ctrl+C while following
				case errors.Is(err, executor.ErrNotRunning) && !lo.Follow:
					return historyFallback(cmd, hq, err)
				}
				return err
			})
		},
	}
	addEnvFlag(cmd, opts)
	cmd.Flags().BoolVar(&lo.Follow, "follow", false, "stream new log lines")
	cmd.Flags().StringVar(&lo.Tail, "tail", "all", "number of lines to show from the end of the logs")
	cmd.Flags().BoolVar(&history, "history", false, "read the logs from the platform's Loki instead of Docker")
	cmd.Flags().DurationVar(&since, "since", 24*time.Hour, "with history: how far back to look")
	return cmd
}

func newExecCmd(opts *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "exec <node> [command...]",
		Short: "Run a command inside a node (default: sh)",
		Long: "Run a command inside a node. Delegates to 'docker exec', which handles\n" +
			"interactive terminals on every platform (ADR-0020).",
		Example: "  envforge exec db\n  envforge exec db psql -U postgres",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			env, err := envName(opts)
			if err != nil {
				return err
			}
			node, command := args[0], args[1:]
			if len(command) == 0 {
				command = []string{"sh"}
			}
			// Check the node exists, for a clearer error than docker's, and find its host.
			nodeHost := spec.LocalHost
			err = withExecutor(cmd, envHosts(cmd, opts, env), func(ex *executor.Executor) error {
				nodes, err := ex.Status(cmd.Context(), env)
				if err != nil {
					return err
				}
				for _, n := range nodes {
					if n.Node == node {
						if n.State != "running" {
							return fmt.Errorf("node %s is %s", node, n.State)
						}
						nodeHost = n.Host
						return nil
					}
				}
				return fmt.Errorf("node %q not found in environment %q", node, env)
			})
			if err != nil {
				return err
			}

			tty := term.IsTerminal(int(os.Stdin.Fd()))
			dockerArgs := []string{"exec", "-i"}
			if tty {
				dockerArgs = append(dockerArgs, "-t")
			}
			dockerArgs = append(dockerArgs, executor.ContainerName(env, node))
			dockerArgs = append(dockerArgs, command...)

			program, args := "docker", dockerArgs
			if nodeHost != spec.LocalHost {
				// A remote node: run the docker CLI on its host, over ssh (ADR-0039).
				if program, args, err = remoteExec(cmd, nodeHost, tty, dockerArgs); err != nil {
					return err
				}
			}
			c := exec.CommandContext(cmd.Context(), program, args...)
			c.Stdin, c.Stdout, c.Stderr = os.Stdin, cmd.OutOrStdout(), cmd.ErrOrStderr()
			if err := c.Run(); err != nil {
				var exitErr *exec.ExitError
				if errors.As(err, &exitErr) {
					return fmt.Errorf("command exited with code %d", exitErr.ExitCode())
				}
				return fmt.Errorf("run docker exec (is the docker CLI installed?): %w", err)
			}
			return nil
		},
	}
	cmd.Flags().SetInterspersed(false) // everything after <node> belongs to the command
	addEnvFlag(cmd, opts)
	return cmd
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print version information",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, _ []string) {
			cmd.Println(version.String())
		},
	}
}

// withDocker connects to the local Docker daemon for the duration of fn.
func withDocker(ctx context.Context, fn func(host.Docker) error) error {
	d, err := host.NewLocal(ctx)
	if err != nil {
		return err
	}
	defer d.Close()
	return fn(d)
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func nodeNames(s *spec.Spec) []string {
	names := make([]string, 0, len(s.Nodes))
	for _, n := range s.Nodes {
		names = append(names, n.Name)
	}
	return names
}

type upOptions struct {
	keep    bool
	timeout time.Duration
}

// runUp creates an environment and records it in the state database.
func runUp(cmd *cobra.Command, s *spec.Spec, file string, o upOptions) error {
	var specPath string
	var specContent []byte
	if file != "" { // generated specs (host agents) have no file
		specPath, _ = filepath.Abs(file)
		specContent, _ = os.ReadFile(file)
	}
	st := openState(cmd)
	if st != nil {
		defer st.Close()
	}
	return withExecutor(cmd, placement.RemoteHosts(s), func(ex *executor.Executor) error {
		start := time.Now()
		ex.KeepOnFailure, ex.StartTimeout = o.keep, o.timeout
		started := false
		ex.Started = func() {
			started = true
			record(cmd, st, func(st *state.Store) error {
				return st.UpStarted(s.Name, specPath, specContent, recordedNodes(s))
			})
		}
		err := ex.Up(cmd.Context(), s)
		if started { // a refused up (environment already exists) changes nothing
			record(cmd, st, func(st *state.Store) error { return st.UpFinished(s.Name, time.Since(start), err) })
		}
		if err == nil {
			// Let each remote host's agent scrape this environment's nodes there.
			for h, d := range ex.Remote {
				if _, aerr := monitor.AttachAgent(cmd.Context(), d, s.Name, h); aerr != nil {
					cmd.PrintErrf("warning: the agent on %s won't scrape %s: %v\n", h, s.Name, aerr)
				}
			}
		}
		return err
	})
}

// runDown removes an environment and records it in the state database.
func runDown(cmd *cobra.Command, env string, remote []string, do executor.DownOptions) error {
	st := openState(cmd)
	if st != nil {
		defer st.Close()
	}
	return withExecutor(cmd, remote, func(ex *executor.Executor) error {
		cmd.Printf("Removing environment %q\n", env)
		start := time.Now()
		if err := ex.Down(cmd.Context(), env, do); err != nil {
			return err
		}
		record(cmd, st, func(st *state.Store) error { return st.Down(env, time.Since(start)) })
		return nil
	})
}
