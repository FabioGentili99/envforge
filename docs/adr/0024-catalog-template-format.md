# 0024. Catalog template format and merge rules

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

Ready-made services (Kafka, Postgres, ...) need sensible defaults: image, environment, health check and data volume. Users still need to override any of it, and contributors should be able to add a service without touching Go code.

## Decision

- A template is `catalog/<name>/template.yaml` with `name`, `description`, `defaultVersion`, `minMemory`, `docs`, `params` (each with `default`, `description`, `required`) and `node`, a **fragment of a regular spec node**.
- Template strings use the same `${...}` syntax as specs (ADR-0022). The variables are `${version}`, `${node}` (the node's name) and each `${<param>}`. Volumes are named `${node}-data`, so two Postgres nodes never share data.
- A user node with `service: <name>` (plus optional `version` and `params`) expands to the template's node, then **user fields win**:
  - scalars (`command`, `healthcheck`, `resources.cpus`, `resources.memory`) replace the template's when set,
  - `env` is merged key by key,
  - `volumes` are merged, and a user volume replaces the template's mounted at the same target,
  - `ports` and `dependsOn` come only from the user (templates never publish host ports).
- After expansion the node is a plain image node. `service`, `version` and `params` are consumed, and a non-YAML `Origin` field ("postgres 17") remains for display in `plan`. The expanded spec is validated again.
- Templates may not use bind mounts or set `name`, `ports` or `dependsOn`. Every built-in template must expand to a valid spec with default params (enforced by a test), use a multi-arch image, and define a health check.
- Unknown services and params are errors that list the valid options. A memory limit below `minMemory` is an error.
- `envforge catalog list` and `envforge catalog show <name>` document the services from the templates themselves. Templates in `~/.envforge/catalog` add to or replace built-in ones (ADR-0018).

## Consequences

- Adding a service is a single YAML file plus a test run.
- The template format reuses the spec model, so new node fields become available to templates for free.
- Exporters and dashboards (Phase 2) will extend the format with optional fields.
