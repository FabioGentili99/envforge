# 0026. Hand-written JSON Schema, kept in sync by tests

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

Editors (VS Code YAML extension, JetBrains) can autocomplete and validate `envforge.yaml` from a JSON Schema. The schema can be generated from the Go structs or written by hand.

## Decision

- Write `schema/envforge.schema.json` by hand (draft 2020-12). That allows rich descriptions, examples (catalog service names), cross-field rules (`oneOf` image/service/build, `dependentRequired` for version/params) and patterns.
- Patterned fields (ports, memory, durations, git URL) also accept any value containing `${`, so interpolated specs don't show false errors.
- Numbers and booleans are accepted where the parser converts them to text (`version: 17`, `ports: [8080]`, env values).
- Tests prevent drift: the schema's properties must equal the Go struct fields, every example must validate, and known-invalid specs must be rejected. The validator library (`santhosh-tekuri/jsonschema`) is a test-only dependency.
- `examples/` contains only runnable specs (each with a `yaml-language-server` modeline). The aspirational ETL spec moved to `docs/vision/`.
- `envforge schema` prints the embedded schema for offline use.

## Consequences

- The schema is structural only. Semantic checks (cycles, port conflicts, catalog lookups, paths) stay in `envforge validate`.
- After publishing, the schema can be submitted to SchemaStore so editors pick it up for `envforge.yaml` automatically.
