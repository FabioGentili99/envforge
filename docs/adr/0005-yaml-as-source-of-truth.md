# 0005. YAML spec as the source of truth, with CLI and Web UI on top

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

The user wants both a declarative file and an interactive interface.

## Decision

An environment is defined only by an `envforge.yaml` file. The CLI consumes it. The Web UI reads and writes it and never holds state the file lacks.

## Consequences

Environments are versionable in git, shareable and reproducible. The UI stays a thin layer.
