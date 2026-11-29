package cli

import (
	"context"
	"fmt"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/FabioGentili99/envforge/internal/monitor"
	"github.com/FabioGentili99/envforge/internal/platform"
)

func newAlertsCmd() *cobra.Command {
	var (
		env     string
		verbose bool
	)
	cmd := &cobra.Command{
		Use:   "alerts",
		Short: "Show the alerts firing on this Docker host",
		Long: "Show the active alerts of the monitoring platform: nodes down, memory near the\n" +
			"limit, CPU throttling, metrics endpoints down, databases unreachable, Kafka lag\n" +
			"growing, host resources. Rules: platform/prometheus/rules (ADR-0032).\n\n" +
			"Alerts are not sent anywhere; they are visible here, in `envforge list`,\n" +
			"`envforge status` and in Grafana.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			alerts, err := (&monitor.Alertmanager{URL: platform.AlertmanagerURL}).Alerts(cmd.Context(), env)
			if err != nil {
				return fmt.Errorf("%w (is the platform running? envforge platform up)", err)
			}
			if len(alerts) == 0 {
				cmd.Println("No alerts firing.")
				return nil
			}
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "SEVERITY\tALERT\tENV\tNODE\tSINCE\tSUMMARY")
			for _, a := range alerts {
				sev := a.Severity
				if a.Suppressed {
					sev += " (suppressed)"
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", sev, a.Name, dash(a.Env), dash(a.Node), since(a.Since), a.Summary)
				if verbose && a.Description != "" {
					fmt.Fprintf(w, "\t\t\t\t\t  %s\n", a.Description)
				}
			}
			return w.Flush()
		},
	}
	cmd.Flags().StringVar(&env, "env", "", "only this environment")
	cmd.Flags().BoolVarP(&verbose, "verbose", "v", false, "also show each alert's description")
	return cmd
}

// firingByEnv returns the number of unsuppressed alerts per environment, or
// nil if the platform is not running. It is quick: `list` and `status` call it.
func firingByEnv(ctx context.Context) map[string]int {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	alerts, err := (&monitor.Alertmanager{URL: platform.AlertmanagerURL}).Alerts(ctx, "")
	if err != nil {
		return nil
	}
	return monitor.CountByEnv(alerts)
}

func sumValues(m map[string]int) int {
	total := 0
	for _, v := range m {
		total += v
	}
	return total
}

func since(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	d := time.Since(t).Round(time.Second)
	switch {
	case d < time.Minute:
		return d.String()
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}
