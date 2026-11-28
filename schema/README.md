# Schema

[`envforge.schema.json`](envforge.schema.json) is the JSON Schema of `envforge.yaml` (draft 2020-12).
Editors use it for autocompletion, hover documentation and validation as you type.
It is embedded in the binary: `envforge schema` prints it.

## VS Code

Install the [YAML extension](https://marketplace.visualstudio.com/items?itemName=redhat.vscode-yaml) (recommended automatically when you open this repository), then either:

- add a first line to the spec (the examples in this repository already have one):

  ```yaml
  # yaml-language-server: $schema=https://raw.githubusercontent.com/FabioGentili99/envforge/main/schema/envforge.schema.json
  ```

- or work offline with a local copy:

  ```sh
  envforge schema > envforge.schema.json
  ```

  ```yaml
  # yaml-language-server: $schema=./envforge.schema.json
  ```

## How it stays correct

The schema is written by hand, for good descriptions. Tests in [`assets_test.go`](../assets_test.go) keep it honest:

- every file in `examples/` must validate against it,
- known-invalid specs must be rejected,
- `${VAR}` values must be accepted in fields with patterns (ports, memory, durations),
- its properties must match the fields of the Go spec types exactly, so a new field can't be added without documenting it here.

The schema checks structure. `envforge validate` additionally checks semantics: dependency cycles, port conflicts, unknown catalog services, missing paths and so on.
