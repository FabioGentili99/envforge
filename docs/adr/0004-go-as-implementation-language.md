# 0004. Go as the implementation language

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

The candidates were Go and Rust.

## Decision

Implement envforge in **Go**.

## Consequences

- The whole ecosystem is Go: Docker/Moby, containerd, buildx, Prometheus, Loki, Grafana Alloy. The official Docker SDK is Go, and those projects' source code serves as reference.
- Cross-compiling for the Raspberry Pi is trivial (`GOOS=linux GOARCH=arm64`).
- Goroutines suit parallel builds, health-check waits and log streaming.
- `embed` ships catalog, blueprints, platform configs and the UI inside one binary (see [0018](0018-embed-assets-in-single-binary.md)).
- Alternative considered: Rust (`bollard`, `tokio`). Viable, but its learning curve would compete with the main topic.
