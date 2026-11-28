package cli

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/goccy/go-yaml"
	"github.com/spf13/cobra"

	"github.com/FabioGentili99/envforge/internal/catalog"
	"github.com/FabioGentili99/envforge/internal/spec"
)

func newCatalogCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "catalog",
		Short: "Browse the ready-made services usable with 'service:'",
	}
	cmd.AddCommand(newCatalogListCmd(), newCatalogShowCmd())
	return cmd
}

func newCatalogListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List available services",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cat, err := catalog.Load(catalog.DefaultUserDir())
			if err != nil {
				return err
			}
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 3, ' ', 0)
			fmt.Fprintln(w, "SERVICE\tVERSION\tMIN MEMORY\tDESCRIPTION")
			for _, name := range cat.Names() {
				t, _ := cat.Get(name)
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", t.Name, t.DefaultVersion, t.MinMemory, t.Description)
			}
			return w.Flush()
		},
	}
}

func newCatalogShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <service>",
		Short: "Show a service's parameters, docs and the node it expands to",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cat, err := catalog.Load(catalog.DefaultUserDir())
			if err != nil {
				return err
			}
			t, err := cat.Get(args[0])
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "%s: %s\n", t.Name, t.Description)
			fmt.Fprintf(out, "Default version: %s   Minimum memory: %s   Source: %s\n\n", t.DefaultVersion, t.MinMemory, t.Source)
			if t.Docs != "" {
				fmt.Fprintf(out, "%s\n", strings.TrimSpace(t.Docs))
			}

			if len(t.Params) > 0 {
				fmt.Fprintln(out, "\nParams:")
				w := tabwriter.NewWriter(out, 0, 0, 3, ' ', 0)
				for _, name := range t.ParamNames() {
					p := t.Params[name]
					def := p.Default
					if p.Required {
						def = "(required)"
					}
					fmt.Fprintf(w, "  %s\t%s\t%s\n", name, def, p.Description)
				}
				if err := w.Flush(); err != nil {
					return err
				}
			}

			// Show what a node named after the service expands to with default params.
			example := &spec.Spec{APIVersion: spec.APIVersion, Name: "example", Nodes: []spec.Node{{Name: t.Name, Service: t.Name}}}
			if err := cat.Expand(example); err != nil {
				return err
			}
			n := example.Nodes[0]
			if n.Healthcheck != nil {
				h := n.Healthcheck.WithDefaults()
				n.Healthcheck = &h
			}
			rendered, err := yaml.Marshal(n)
			if err != nil {
				return err
			}
			fmt.Fprintf(out, "\nUsage:\n  - name: %s\n    service: %s\n\nExpands to (default params):\n%s", t.Name, t.Name, indent(string(rendered), "  "))
			return nil
		},
	}
}

func indent(s, prefix string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	return prefix + strings.Join(lines, "\n"+prefix) + "\n"
}
