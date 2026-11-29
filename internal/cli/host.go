package cli

import (
	"context"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/FabioGentili99/envforge/internal/build"
	"github.com/FabioGentili99/envforge/internal/host"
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
	cmd.AddCommand(newHostAddCmd(), newHostListCmd(), newHostCheckCmd(), newHostRemoveCmd())
	return cmd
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
