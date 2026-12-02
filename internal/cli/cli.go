// Package cli implements the envforge command-line interface.
package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/spf13/cobra"

	"github.com/FabioGentili99/envforge/internal/catalog"
	"github.com/FabioGentili99/envforge/internal/placement"
	"github.com/FabioGentili99/envforge/internal/platform"
	"github.com/FabioGentili99/envforge/internal/spec"
	"github.com/FabioGentili99/envforge/internal/version"
)

// options holds flags shared by several commands.
type options struct {
	file string // -f, path to the spec
	env  string // --env, overrides the spec's name for commands that don't need the spec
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
		newPlanCmd(opts),
		newBuildCmd(opts),
		newUpCmd(opts),
		newDownCmd(opts),
		newStatusCmd(opts),
		newLogsCmd(opts),
		newExecCmd(opts),
		newListCmd(),
		newHistoryCmd(),
		newDoctorCmd(),
		newPlatformCmd(),
		newAlertsCmd(),
		newChaosCmd(opts),
		newExperimentCmd(opts),
		newHostCmd(),
		newInitCmd(),
		newBlueprintCmd(),
		newSnapshotCmd(opts),
		newUICmd(),
		newCatalogCmd(),
		newSchemaCmd(),
		newVersionCmd(),
	)
	return root
}

// loadSpec loads the spec, expands catalog services and validates the result.
func loadSpec(opts *options) (*spec.Spec, error) {
	data, err := os.ReadFile(opts.file)
	if err != nil {
		return nil, err
	}
	return loadSpecData(opts.file, data)
}

// loadSpecData loads, expands and checks a spec whose content is given (the UI's editor).
func loadSpecData(file string, data []byte) (*spec.Spec, error) {
	opts := &options{file: file}
	s, err := spec.LoadData(file, data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", opts.file, err)
	}
	if s.Name == platform.Name {
		return nil, fmt.Errorf("%s: the environment name %q is reserved for `envforge platform`", opts.file, platform.Name)
	}
	if platform.IsAgentEnv(s.Name) {
		return nil, fmt.Errorf("%s: environment names starting with %q are reserved for host agents (envforge host bootstrap)", opts.file, platform.AgentPrefix)
	}
	cat, err := catalog.Load(catalog.DefaultUserDir())
	if err != nil {
		return nil, err
	}
	if err := cat.Expand(s); err != nil {
		return nil, fmt.Errorf("%s: %w", opts.file, err)
	}
	// Templates contribute health checks and volumes: validate the expanded result too.
	if err := s.Validate(); err != nil {
		return nil, fmt.Errorf("%s (after expanding services): %w", opts.file, err)
	}
	// Placement: registered hosts, memory declared on remote hosts, cross-host ports (ADR-0038).
	reg, err := loadHosts()
	if err != nil {
		return nil, err
	}
	if err := placement.Check(s, reg); err != nil {
		return nil, fmt.Errorf("%s: %w", opts.file, err)
	}
	return s, nil
}

// addEnvFlag adds --env to commands that act on a running environment.
func addEnvFlag(cmd *cobra.Command, opts *options) {
	cmd.Flags().StringVar(&opts.env, "env", "", "environment name (default: name from the spec file)")
}

// envName resolves the environment name: --env wins, otherwise the spec's name.
func envName(opts *options) (string, error) {
	if opts.env != "" {
		return opts.env, nil
	}
	s, err := loadSpec(opts)
	if err != nil {
		return "", fmt.Errorf("%w (or pass --env)", err)
	}
	return s.Name, nil
}
