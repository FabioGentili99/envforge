package cli

import (
	"github.com/spf13/cobra"

	envforge "github.com/FabioGentili99/envforge"
)

const schemaHelp = `Print the JSON Schema of envforge.yaml, for editor autocompletion and validation.

With the VS Code YAML extension (redhat.vscode-yaml), save it and add this
first line to your envforge.yaml:

  envforge schema > envforge.schema.json
  # yaml-language-server: $schema=./envforge.schema.json

or map it for all specs in your VS Code settings.json:

  "yaml.schemas": { "./envforge.schema.json": "envforge.yaml" }`

func newSchemaCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "schema",
		Short: "Print the JSON Schema of envforge.yaml (for editors)",
		Long:  schemaHelp,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			data, err := envforge.Schema.ReadFile("schema/envforge.schema.json")
			if err != nil {
				return err
			}
			_, err = cmd.OutOrStdout().Write(data)
			return err
		},
	}
}
