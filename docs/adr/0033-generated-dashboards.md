# 0033. Grafana dashboards are generated from Python

- **Status**: Accepted
- **Date**: 2026-11-29

## Context

The platform provisions Grafana dashboards from JSON files ([ADR-0028](0028-platform-as-an-environment.md)). With five dashboards (environment overview, PostgreSQL, Kafka, Redis, ETL pipeline), the JSON runs to thousands of lines, mostly repeated boilerplate: grid positions, datasource references, legend options. Reviewing a change in that JSON is hard, and so is keeping the dashboards consistent with each other.

## Decision

- **Generator**: [`tools/grafana/dashboards.py`](../../tools/grafana/dashboards.py) builds every dashboard, using only the Python 3 standard library. A small `Dashboard` class lays panels out left to right in rows of 24 columns, so nobody counts grid coordinates, and adds the shared parts: the `envforge` tag, a dropdown linking all envforge dashboards that keeps the selected environment, and the defaults for each panel type.
- **Generated files are committed**: `platform/grafana/dashboards/*.json` stay in the repository, because the binary embeds them ([ADR-0018](0018-embed-assets-in-single-binary.md)) and building envforge must not need Python. `make dashboards` regenerates them. CI runs the generator and fails if the result differs from the committed files.
- **Python, not Go**: a dashboard is a nested JSON document, and Python dicts express one with the least ceremony. The generator is a development tool used only by people changing dashboards; it isn't a runtime dependency. Grafonnet (Jsonnet) was rejected as one more language and toolchain to learn for five dashboards.
- **Conventions**: fixed uids (`envforge-<name>`), an `env` variable on every dashboard, and a `node` (or `Exporter`) variable where several nodes can match. Service dashboards select the exporter node that the catalog adds ([ADR-0031](0031-service-metrics.md)).

## Consequences

- A dashboard change is a readable diff of Python, plus the regenerated JSON.
- `go test ./internal/platform` checks the generated files: valid JSON, fixed uids, unique panel ids, no undefined variables.
- Contributors who change dashboards need Python 3.9+, and the CI check catches anyone who edits the JSON by hand.
