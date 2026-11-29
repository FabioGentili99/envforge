package cli

import (
	"fmt"
	"path/filepath"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/FabioGentili99/envforge/internal/blueprint"
)

func newInitCmd() *cobra.Command {
	var opts blueprint.Options
	cmd := &cobra.Command{
		Use:   "init <blueprint> [dir]",
		Short: "Start a project from a blueprint (envforge blueprint list)",
		Long: "Copy a blueprint, a runnable starter project with its spec, code, README and\n" +
			"experiments, into a folder (default: ./<blueprint>), ready for `envforge up`.\n" +
			"--name sets the environment name, also in the README's commands (ADR-0042).",
		Example: "  envforge init web-app\n  envforge init microservices myshop --name myshop",
		Args:    cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := blueprint.Get(args[0])
			if err != nil {
				return err
			}
			opts.Dir = b.Name
			if len(args) == 2 {
				opts.Dir = args[1]
			}
			res, err := blueprint.Init(b, opts)
			if err != nil {
				return err
			}
			abs, _ := filepath.Abs(opts.Dir)
			cmd.Printf("✓ %s: %d files in %s (environment %q)\n\nNext:\n", b.Name, len(res.Files), abs, res.Env)
			cmd.Printf("  cd %s\n  envforge plan\n  envforge up\n  # then read README.md, if there is one\n", opts.Dir)
			return nil
		},
	}
	cmd.Flags().StringVar(&opts.Name, "name", "", "environment name (default: the blueprint's)")
	cmd.Flags().BoolVar(&opts.Force, "force", false, "write into a non-empty folder")
	return cmd
}

func newBlueprintCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "blueprint",
		Short: "List the starter projects for `envforge init`",
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List the blueprints",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			all, err := blueprint.List()
			if err != nil {
				return err
			}
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 3, ' ', 0)
			fmt.Fprintln(w, "BLUEPRINT\tDESCRIPTION")
			for _, b := range all {
				fmt.Fprintf(w, "%s\t%s\n", b.Name, b.Description)
			}
			if err := w.Flush(); err != nil {
				return err
			}
			cmd.Println("\nStart one with: envforge init <blueprint> [dir]")
			return nil
		},
	})
	return cmd
}
