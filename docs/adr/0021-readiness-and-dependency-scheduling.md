# 0021. Readiness semantics and dependency scheduling

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

`dependsOn` needs a precise meaning of "ready", and a strategy for starting nodes.

## Decision

- A node is **ready** when its container is running and, if it has a health check (from the spec or the image's `HEALTHCHECK`), Docker reports it `healthy`.
- Health checks use Docker's native `HEALTHCHECK` (`CMD-SHELL`), with faster defaults than Docker's (2s interval, 5s timeout, 30 retries). envforge polls the container state.
- **Scheduling**: one goroutine per node. Each waits for its dependencies' "ready" channels, starts, waits until ready, and closes its own channel. Independent branches start in parallel. The first failure cancels everything, and `up` rolls back.
- `up` fails fast when a node exits, becomes `unhealthy`, or the global `--timeout` (default 5m) expires.
- Images are pulled in parallel (max 3) **before** any resource is created, so a bad image reference leaves nothing behind.
- `envforge plan` shows the dependency **waves** (Kahn's algorithm) for readability. Execution is event-driven, not wave-by-wave.

## Consequences

- One-shot nodes that exit with code 0 (e.g. a migration job) are currently treated as failures. A future `dependsOn` condition such as `completed` can add that.
- Readiness relies on Docker's health state, so `docker ps` and envforge always agree.
