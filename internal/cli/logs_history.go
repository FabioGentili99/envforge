package cli

import (
	"fmt"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/FabioGentili99/envforge/internal/monitor"
	"github.com/FabioGentili99/envforge/internal/platform"
)

// maxHistoryLines matches Loki's default max_entries_limit_per_query.
const maxHistoryLines = 5000

type historyQuery struct {
	env   string
	nodes []string
	since time.Duration
	tail  string // "all" or a number of lines
}

// historyFallback is used when the environment is not running: logs come from
// Loki if the platform keeps them, otherwise the original error stands.
func historyFallback(cmd *cobra.Command, q historyQuery, notRunning error) error {
	loki := &monitor.Loki{URL: platform.LokiURL}
	if loki.Ready(cmd.Context()) != nil {
		return fmt.Errorf("%w (with the platform running, logs are kept after down: envforge platform up)", notRunning)
	}
	cmd.PrintErrf("Environment %q is not running: showing logs kept by the platform (last %s).\n", q.env, q.since)
	return printHistory(cmd, q)
}

func printHistory(cmd *cobra.Command, q historyQuery) error {
	limit := maxHistoryLines
	if q.tail != "all" {
		n, err := strconv.Atoi(q.tail)
		if err != nil || n <= 0 {
			return fmt.Errorf("--tail must be a positive number or \"all\", got %q", q.tail)
		}
		limit = min(n, maxHistoryLines)
	}
	lq := monitor.LogQuery{Env: q.env, Nodes: q.nodes, Start: time.Now().Add(-q.since), Limit: limit}
	lines, err := (&monitor.Loki{URL: platform.LokiURL}).Query(cmd.Context(), lq)
	if err != nil {
		return fmt.Errorf("%w (is the platform running? envforge platform up)", err)
	}
	if len(lines) == 0 {
		cmd.PrintErrf("No log lines for %s in the last %s.\n", lq.Selector(), q.since)
		return nil
	}

	width, nodes := 0, map[string]bool{}
	for _, l := range lines {
		width = max(width, len(l.Node))
		nodes[l.Node] = true
	}
	out := cmd.OutOrStdout()
	for _, l := range lines {
		ts := l.Time.Local().Format("2006-01-02 15:04:05.000")
		if len(nodes) > 1 {
			fmt.Fprintf(out, "%s %-*s | %s\n", ts, width, l.Node, l.Line)
		} else {
			fmt.Fprintf(out, "%s %s\n", ts, l.Line)
		}
	}
	if len(lines) == limit && q.tail == "all" {
		cmd.PrintErrf("(showing the newest %d lines; narrow it down with --since or node names, or explore in Grafana)\n", limit)
	}
	return nil
}
