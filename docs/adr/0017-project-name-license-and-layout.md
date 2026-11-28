# 0017. Project name, license and repository layout

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

The project will be published on GitHub and should be intuitive for contributors.

## Decision

- Name **envforge**. Module path `github.com/FabioGentili99/envforge`. Binary `envforge`. Spec file `envforge.yaml`. Labels `envforge.*`. User dir `~/.envforge`.
- License **MIT**.
- Layout follows common Go conventions: `cmd/envforge` (entrypoint), `internal/` (non-importable packages), top-level data dirs (`catalog/`, `blueprints/`, `platform/`, `schema/`), `examples/`, `docs/` + `docs/adr/`.
- Standard community files: `README.md`, `LICENSE`, `CONTRIBUTING.md`, `CHANGELOG.md` ([Keep a Changelog](https://keepachangelog.com)), `.github/` templates and CI.
- [Conventional Commits](https://www.conventionalcommits.org) and [Semantic Versioning](https://semver.org).

## Consequences

Familiar structure for Go developers. Everything is `internal/` until there is a reason to expose a public API.
