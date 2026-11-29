package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/FabioGentili99/envforge/internal/executor"
	"github.com/FabioGentili99/envforge/internal/host"
	"github.com/FabioGentili99/envforge/internal/monitor"
	"github.com/FabioGentili99/envforge/internal/platform"
)

func newPlatformCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "platform",
		Short: "Manage the monitoring platform shared by all environments",
		Long: "The platform is a long-lived environment named \"platform\" that monitors every\n" +
			"environment on this Docker host: cAdvisor and node_exporter collect metrics,\n" +
			"Prometheus stores them (15 days), Grafana shows them.\n\n" +
			"Metric history survives `envforge down` and `envforge platform down`;\n" +
			"`envforge platform down --volumes` deletes it.",
	}
	cmd.AddCommand(newPlatformUpCmd(), newPlatformDownCmd(), newPlatformStatusCmd())
	return cmd
}

func newPlatformUpCmd() *cobra.Command {
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "up",
		Short: "Start the monitoring platform",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			reg, err := loadHosts()
			if err != nil {
				return err
			}
			if len(reg.Hosts) > 0 {
				// Remote hosts' agents push metrics and logs here (ADR-0041).
				os.Setenv("ENVFORGE_PLATFORM_BIND", "0.0.0.0")
				cmd.Println("Remote hosts are registered: Prometheus (9090) and Loki (3100) accept pushes from the LAN; Grafana stays on localhost.")
			}
			s, dir, err := platform.Load()
			if err != nil {
				return err
			}
			err = runUp(cmd, s, platform.SpecPath(dir), upOptions{timeout: timeout})
			running := errors.Is(err, executor.ErrAlreadyExists)
			if err != nil && !running {
				return err
			}
			// A new scraper starts with no environment networks: attach to all of them.
			// Running it again when the platform is already up repairs missing attachments.
			_ = withDocker(cmd.Context(), func(d host.Docker) error {
				envs, err := monitor.AttachAll(cmd.Context(), d)
				if err != nil {
					cmd.PrintErrf("warning: service metrics: %v\n", err)
				}
				if len(envs) > 0 {
					cmd.Printf("✓ scraping service metrics of: %s\n", strings.Join(envs, ", "))
				}
				return nil
			})
			if running {
				cmd.Println("The platform is already running.")
			} else {
				cmd.Printf("\nThe platform is up (config in %s).\n", dir)
			}
			printPlatformURLs(cmd)
			return nil
		},
	}
	cmd.Flags().DurationVar(&timeout, "timeout", executor.DefaultStartTimeout, "maximum time for all services to become ready")
	return cmd
}

func newPlatformDownCmd() *cobra.Command {
	var do executor.DownOptions
	cmd := &cobra.Command{
		Use:   "down",
		Short: "Stop the monitoring platform (metric history is kept)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runDown(cmd, platform.Name, nil, do)
		},
	}
	cmd.Flags().BoolVar(&do.RemoveVolumes, "volumes", false, "also delete the metric history and Grafana data")
	return cmd
}

func newPlatformStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show the platform services and their URLs",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withDocker(cmd.Context(), func(d host.Docker) error {
				nodes, err := (&executor.Executor{Docker: d}).Status(cmd.Context(), platform.Name)
				if err != nil {
					return err
				}
				if len(nodes) == 0 {
					cmd.Println("The platform is not running. Start it with: envforge platform up")
					return nil
				}
				w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 3, ' ', 0)
				fmt.Fprintln(w, "SERVICE\tSTATE\tHEALTH\tSTATUS\tPORTS")
				for _, n := range nodes {
					fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", n.Node, n.State, dash(n.Health), n.Status, dash(n.Ports))
				}
				if err := w.Flush(); err != nil {
					return err
				}
				cmd.Println()
				printPlatformURLs(cmd)
				return nil
			})
		},
	}
}

func printPlatformURLs(cmd *cobra.Command) {
	cmd.Printf("  Grafana:    %s  (dashboards in the envforge folder)\n", platform.GrafanaURL)
	cmd.Printf("  Prometheus: %s\n", platform.PrometheusURL)
}

// attachScraper lets the platform scrape the environment's metrics endpoints.
// Without the platform it does nothing; failures only warn (the environment works).
func attachScraper(cmd *cobra.Command, env string) {
	_ = withDocker(cmd.Context(), func(d host.Docker) error {
		if _, err := monitor.Attach(cmd.Context(), d, env); err != nil {
			cmd.PrintErrf("warning: service metrics of %s won't be collected: %v\n", env, err)
		}
		return nil
	})
}

// platformRunning reports whether the platform's Grafana is running, so
// commands can print dashboard links. Errors count as "not running".
func platformRunning(cmd *cobra.Command) bool {
	running := false
	_ = withDocker(cmd.Context(), func(d host.Docker) error {
		nodes, err := (&executor.Executor{Docker: d}).Status(cmd.Context(), platform.Name)
		for _, n := range nodes {
			if n.Node == platform.Grafana && n.State == "running" {
				running = true
			}
		}
		return err
	})
	return running
}
