# 0006. Immutable environments

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

Live changes (adding nodes, resizing) are not required.

## Decision

`up` creates an environment, `down` destroys it. Changing the spec means recreating the environment.

## Consequences

Much simpler planner and executor (no partial-update reconciliation). Snapshots ([architecture §9](../architecture.md)) cover the "keep my data" need.

Refined by [0023](0023-volume-lifecycle.md): named volumes deliberately outlive `down`.
