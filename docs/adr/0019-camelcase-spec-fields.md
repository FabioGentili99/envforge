# 0019. camelCase field names in envforge.yaml

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

The spec mixed conventions: `apiVersion` (Kubernetes style) and `depends_on` (Compose style). A public tool needs one rule.

## Decision

Every field in `envforge.yaml` and in catalog templates uses **camelCase**: `apiVersion`, `dependsOn`, `startPeriod`, `minMemory`.

## Consequences

Consistent with `apiVersion` and with Kubernetes manifests, which the target users already know. Compose users must write `dependsOn` instead of `depends_on`. Strict parsing reports the mistake as an unknown field.
