// Package cli implements the envforge command-line interface.
//
// It is intentionally dependency-free for now. It will move to
// github.com/spf13/cobra when the Phase 1 commands are added.
package cli

import (
	"fmt"
	"io"

	"github.com/FabioGentili99/envforge/internal/version"
)

const usage = `envforge builds multi-node test environments for distributed systems.

Usage:
  envforge <command> [flags]

Commands:
  version     Print version information
  help        Show this help

More commands (validate, plan, up, down, status, logs, ...) are on the roadmap:
https://github.com/FabioGentili99/envforge/blob/main/docs/roadmap.md
`

// Run executes the CLI with the given arguments and returns the process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, usage)
		return 0
	}
	switch args[0] {
	case "version", "--version", "-v":
		fmt.Fprintln(stdout, version.String())
		return 0
	case "help", "--help", "-h":
		fmt.Fprint(stdout, usage)
		return 0
	default:
		fmt.Fprintf(stderr, "envforge: unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}
