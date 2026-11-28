# 0018. Embed catalog, blueprints and platform configs in a single binary

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

Users should install one file. Catalog templates and configs should still be easy to find and contribute to.

## Decision

Keep these as plain files in top-level directories (`catalog/`, `blueprints/`, `platform/`, `schema/`). The root package (`assets.go`) embeds them with `//go:embed`. A user directory (`~/.envforge/catalog`) can add or override templates.

## Consequences

Single-binary distribution, and contributors add a service by adding a folder. Embedded assets require a rebuild to change.
