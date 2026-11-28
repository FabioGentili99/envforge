package cli

import (
	"fmt"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/FabioGentili99/envforge/internal/executor"
	"github.com/FabioGentili99/envforge/internal/host"
	"github.com/FabioGentili99/envforge/internal/spec"
	"github.com/FabioGentili99/envforge/internal/version"
)

func newValidateCmd(opts *options) *cobra.Command {
	return &cobra.Command{
		Use:   "validate",
		Short: "Check the environment spec for errors",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := spec.Load(opts.file)
			if err != nil {
				return fmt.Errorf("%s: %w", opts.file, err)
			}
			cmd.Printf("✓ %s is valid (environment %q, %d nodes)\n", opts.file, s.Name, len(s.Nodes))
			return nil
		},
	}
}

func newUpCmd(opts *options) *cobra.Command {
	var keep bool
	cmd := &cobra.Command{
		Use:   "up",
		Short: "Create and start the environment",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := spec.Load(opts.file)
			if err != nil {
				return fmt.Errorf("%s: %w", opts.file, err)
			}
			d, err := host.NewLocal(cmd.Context())
			if err != nil {
				return err
			}
			defer d.Close()

			ex := &executor.Executor{Docker: d, Out: cmd.OutOrStdout(), KeepOnFailure: keep}
			if err := ex.Up(cmd.Context(), s); err != nil {
				return err
			}
			cmd.Printf("\nEnvironment %q is up. Nodes reach each other by name. Try:\n", s.Name)
			cmd.Printf("  envforge status -f %s\n", opts.file)
			cmd.Printf("  docker logs -f %s\n", executor.ContainerName(s.Name, s.Nodes[len(s.Nodes)-1].Name))
			return nil
		},
	}
	cmd.Flags().BoolVar(&keep, "keep-on-failure", false, "don't roll back if creation fails (for debugging)")
	return cmd
}

func newDownCmd(opts *options) *cobra.Command {
	var env string
	cmd := &cobra.Command{
		Use:   "down",
		Short: "Stop and remove the environment",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			name, err := envName(opts, env)
			if err != nil {
				return err
			}
			d, err := host.NewLocal(cmd.Context())
			if err != nil {
				return err
			}
			defer d.Close()

			cmd.Printf("Removing environment %q\n", name)
			ex := &executor.Executor{Docker: d, Out: cmd.OutOrStdout()}
			return ex.Down(cmd.Context(), name)
		},
	}
	cmd.Flags().StringVar(&env, "env", "", "environment name (default: name from the spec file)")
	return cmd
}

func newStatusCmd(opts *options) *cobra.Command {
	var env string
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show the live state of the environment's nodes",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			name, err := envName(opts, env)
			if err != nil {
				return err
			}
			d, err := host.NewLocal(cmd.Context())
			if err != nil {
				return err
			}
			defer d.Close()

			ex := &executor.Executor{Docker: d}
			nodes, err := ex.Status(cmd.Context(), name)
			if err != nil {
				return err
			}
			if len(nodes) == 0 {
				cmd.Printf("Environment %q is not running.\n", name)
				return nil
			}
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 3, ' ', 0)
			fmt.Fprintln(w, "NODE\tIMAGE\tSTATE\tSTATUS")
			for _, n := range nodes {
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", n.Node, n.Image, n.State, n.Status)
			}
			return w.Flush()
		},
	}
	cmd.Flags().StringVar(&env, "env", "", "environment name (default: name from the spec file)")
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
