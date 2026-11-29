package cli

import (
	"context"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/moby/moby/client"
	"github.com/spf13/cobra"

	"github.com/FabioGentili99/envforge/internal/build"
	"github.com/FabioGentili99/envforge/internal/executor"
	"github.com/FabioGentili99/envforge/internal/host"
	"github.com/FabioGentili99/envforge/internal/monitor"
	"github.com/FabioGentili99/envforge/internal/platform"
	"github.com/FabioGentili99/envforge/internal/spec"
	"github.com/FabioGentili99/envforge/internal/state"
)

func newHostCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "host",
		Short: "Manage the remote Docker hosts nodes can run on (e.g. Raspberry Pis)",
		Long: "Remote hosts are machines with Docker Engine that envforge reaches over SSH\n" +
			"(ADR-0008, ADR-0037). They are kept in ~/.envforge/hosts.yaml. The machine running\n" +
			"envforge is always available as host \"local\".\n\n" +
			"A host may have several ssh targets, tried in order: e.g. its Ethernet address\n" +
			"first and its Wi-Fi address as a fallback.",
	}
	cmd.AddCommand(newHostAddCmd(), newHostListCmd(), newHostCheckCmd(), newHostRemoveCmd(),
		newHostBootstrapCmd(), newHostUnbootstrapCmd())
	return cmd
}

func newHostBootstrapCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "bootstrap <name>",
		Short: "Install the monitoring agent on a host (metrics, logs, temperature)",
		Long: "Run the envforge agent on a remote host: one Grafana Alloy, as environment\n" +
			"\"agents-<name>\", that collects container and host metrics (including the\n" +
			"temperature of a Raspberry Pi), scrapes the `metrics:` endpoints of nodes on the\n" +
			"host, ships their logs, and pushes everything to the platform on this machine\n" +
			"(ADR-0041). Running it again replaces the agent.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			reg, err := loadHosts()
			if err != nil {
				return err
			}
			if _, ok := reg.Get(name); !ok {
				return fmt.Errorf("unknown host %q (hosts: %s)", name, strings.Join(reg.Names(), ", "))
			}
			conns, addrs, err := connectHosts(cmd.Context(), []string{name})
			for _, c := range conns {
				c.Close()
			}
			if err != nil {
				return err
			}
			checkPlatformIngest(cmd)
			s, err := platform.AgentSpec(name, addrs[spec.LocalHost])
			if err != nil {
				return err
			}
			// Replace a running agent (its read positions survive in the alloy-data volume).
			err = withExecutor(cmd, []string{name}, func(ex *executor.Executor) error {
				nodes, err := ex.Status(cmd.Context(), s.Name)
				if err != nil || len(nodes) == 0 {
					return err
				}
				cmd.Printf("Replacing the agent on %s\n", name)
				return ex.Down(cmd.Context(), s.Name, executor.DownOptions{})
			})
			if err != nil {
				return err
			}
			if err := runUp(cmd, s, "", upOptions{timeout: 5 * time.Minute}); err != nil {
				return err
			}
			// Scrape the environments already running on the host.
			_ = withExecutor(cmd, []string{name}, func(ex *executor.Executor) error {
				envs, err := monitor.AttachAgentAll(cmd.Context(), ex.Remote[name], name)
				if err != nil {
					cmd.PrintErrf("warning: %v\n", err)
				}
				if len(envs) > 0 {
					cmd.Printf("✓ scraping service metrics of: %s\n", strings.Join(envs, ", "))
				}
				return nil
			})
			cmd.Printf("\n✓ the agent on %s pushes metrics to %s:9090 and logs to %s:3100\n", name, addrs[spec.LocalHost], addrs[spec.LocalHost])
			cmd.Printf("  its series and log lines carry host=%q; remove it with: envforge host unbootstrap %s\n", name, name)
			return nil
		},
	}
}

func newHostUnbootstrapCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "unbootstrap <name>",
		Short: "Remove the monitoring agent from a host",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runDown(cmd, platform.AgentEnv(args[0]), []string{args[0]}, executor.DownOptions{RemoveVolumes: true})
		},
	}
}

// checkPlatformIngest warns when remote agents can't push to the platform:
// it isn't running, or its Prometheus is bound to localhost only.
func checkPlatformIngest(cmd *cobra.Command) {
	_ = withDocker(cmd.Context(), func(d host.Docker) error {
		res, err := d.ContainerInspect(cmd.Context(), platform.Name+"-"+platform.Prometheus, client.ContainerInspectOptions{})
		if err != nil || res.Container.State == nil || !res.Container.State.Running {
			cmd.PrintErrln("warning: the platform is not running; the agent will retry until it is: envforge platform up")
			return nil
		}
		if hc := res.Container.HostConfig; hc != nil {
			for _, bindings := range hc.PortBindings {
				for _, b := range bindings {
					if b.HostIP.IsLoopback() {
						cmd.PrintErrln("warning: the platform accepts connections from this machine only (it was started before any host was added);\n" +
							"         restart it so remote agents can push: envforge platform down && envforge platform up")
						return nil
					}
				}
			}
		}
		return nil
	})
}

func loadHosts() (*host.Registry, error) {
	home, err := state.Home()
	if err != nil {
		return nil, err
	}
	return host.LoadRegistry(host.RegistryPath(home))
}

func newHostAddCmd() *cobra.Command {
	var (
		h       host.Host
		noCheck bool
	)
	cmd := &cobra.Command{
		Use:   "add <name> <user@address[:port]>...",
		Short: "Register a remote host (replaces a host of the same name)",
		Example: "  envforge host add pi1 pi@192.168.1.60                      # one address\n" +
			"  envforge host add pi1 pi@192.168.1.61 pi@192.168.1.60      # Ethernet first, then Wi-Fi\n" +
			"  envforge host add pi1 pi@raspberrypi.local --identity ~/.ssh/id_ed25519",
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			h.Name, h.SSH = args[0], args[1:]
			if h.Reserve != "" {
				if _, err := spec.ParseMemory(h.Reserve); err != nil {
					return fmt.Errorf("--reserve: %w", err)
				}
			}
			reg, err := loadHosts()
			if err != nil {
				return err
			}
			if err := reg.Add(h); err != nil {
				return err
			}
			if !noCheck {
				if err := checkHost(cmd, h); err != nil {
					return fmt.Errorf("%w\nnot saved; fix the access, or add it anyway with --no-check", err)
				}
			}
			if err := reg.Save(); err != nil {
				return err
			}
			cmd.Printf("✓ host %s saved\n", h.Name)
			return nil
		},
	}
	cmd.Flags().StringVar(&h.IdentityFile, "identity", "", "private key for ssh (default: your ssh config and agent)")
	cmd.Flags().StringVar(&h.Reserve, "reserve", "", "memory kept free for the OS and agents (default "+host.DefaultReserve+")")
	cmd.Flags().BoolVar(&noCheck, "no-check", false, "save without connecting (e.g. the host is offline)")
	return cmd
}

func newHostListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the registered hosts",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			reg, err := loadHosts()
			if err != nil {
				return err
			}
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 3, ' ', 0)
			fmt.Fprintln(w, "NAME\tSSH (tried in order)\tRESERVE")
			fmt.Fprintln(w, "local\t- (this machine)\t-")
			for _, h := range reg.Hosts {
				fmt.Fprintf(w, "%s\t%s\t%s\n", h.Name, strings.Join(h.SSH, ", "), h.ReserveOrDefault())
			}
			if err := w.Flush(); err != nil {
				return err
			}
			if len(reg.Hosts) == 0 {
				cmd.Println("\nNo remote hosts yet. Add one with: envforge host add <name> <user@address>")
			}
			return nil
		},
	}
}

func newHostCheckCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "check [name...]",
		Short: "Connect to hosts and report Docker, architecture, memory and limitations",
		RunE: func(cmd *cobra.Command, args []string) error {
			reg, err := loadHosts()
			if err != nil {
				return err
			}
			names := args
			if len(names) == 0 {
				names = reg.Names()
			}
			if len(names) == 0 {
				cmd.Println("No remote hosts registered.")
				return nil
			}
			failed := 0
			for _, name := range names {
				h, ok := reg.Get(name)
				if !ok {
					return fmt.Errorf("unknown host %q (hosts: %s)", name, strings.Join(reg.Names(), ", "))
				}
				if err := checkHost(cmd, h); err != nil {
					cmd.Printf("✗ %s: %v\n", name, err)
					failed++
				}
			}
			if failed > 0 {
				return fmt.Errorf("%d host(s) not reachable", failed)
			}
			return nil
		},
	}
}

// checkHost connects to the host and prints what it found.
func checkHost(cmd *cobra.Command, h host.Host) error {
	ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
	defer cancel()
	start := time.Now()
	conn, err := host.ConnectRemote(ctx, h)
	if err != nil {
		return err
	}
	defer conn.Close()
	f, err := host.GetFacts(ctx, conn)
	if err != nil {
		return err
	}
	reserve, _ := spec.ParseMemory(h.ReserveOrDefault())
	cmd.Printf("✓ %s via %s (%s)\n", h.Name, conn.Target, time.Since(start).Round(10*time.Millisecond))
	cmd.Printf("    Docker %s on %s, kernel %s\n", f.ServerVersion, f.OS, f.Kernel)
	cmd.Printf("    %s, %d CPUs, %s memory (%s for nodes after the %s reserve)\n",
		f.Platform(), f.CPUs, mib(f.Memory), mib(f.Memory-reserve), h.ReserveOrDefault())
	cmd.Printf("    cgroup v%s (%s driver)\n", f.CgroupVersion, f.CgroupDriver)
	if t, err := host.ParseTarget(conn.Target); err == nil {
		if build.HasBuildx(ctx, t, h.IdentityFile) {
			cmd.Printf("    builds: buildx (BuildKit), native %s\n", f.Platform())
		} else {
			cmd.Printf("    builds: legacy docker build, native %s (install docker-buildx-plugin for BuildKit)\n", f.Platform())
		}
	}
	for _, w := range f.Warnings() {
		cmd.Printf("    ! %s\n", w)
	}
	return nil
}

func mib(b int64) string {
	if b < 0 {
		b = 0
	}
	if b >= 1<<30 {
		return fmt.Sprintf("%.1f GiB", float64(b)/(1<<30))
	}
	return fmt.Sprintf("%d MiB", b>>20)
}

func newHostRemoveCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "remove <name>",
		Short: "Unregister a host (nothing on the host is changed)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			reg, err := loadHosts()
			if err != nil {
				return err
			}
			if !reg.Remove(args[0]) {
				return fmt.Errorf("unknown host %q", args[0])
			}
			if err := reg.Save(); err != nil {
				return err
			}
			cmd.Printf("✓ host %s removed\n", args[0])
			return nil
		},
	}
}
