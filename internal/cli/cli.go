// Package cli implements the envforge command-line interface.
package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/spf13/cobra"

	"github.com/FabioGentili99/envforge/internal/spec"
	"github.com/FabioGentili99/envforge/internal/version"
)

// options holds flags shared by all commands.
type options struct {
	file string
}

// Run executes the CLI with the given arguments and returns the process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	root := newRootCmd()
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	if err := root.ExecuteContext(ctx); err != nil {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	}
	return 0
}

func newRootCmd() *cobra.Command {
	opts := &options{}
	root := &cobra.Command{
		Use:           "envforge",
		Short:         "Build multi-node test environments for distributed systems",
		Version:       version.String(),
		SilenceUsage:  true, // don't print usage on runtime errors
		SilenceErrors: true, // Run prints errors itself
	}
	root.SetVersionTemplate("{{.Version}}\n")
	root.PersistentFlags().StringVarP(&opts.file, "file", "f", spec.DefaultFile, "path to the environment spec")

	root.AddCommand(
		newValidateCmd(opts),
		newUpCmd(opts),
		newDownCmd(opts),
		newStatusCmd(opts),
		newVersionCmd(),
	)
	return root
}

// envName resolves the environment name: the --env flag wins, otherwise the spec's name.
func envName(opts *options, flag string) (string, error) {
	if flag != "" {
		return flag, nil
	}
	s, err := spec.Load(opts.file)
	if err != nil {
		return "", fmt.Errorf("%s: %w (or pass --env)", opts.file, err)
	}
	return s.Name, nil
}
