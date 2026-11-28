# 0014. One node is one container with one main process

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

A "node" could be a single-service container or a VM-like system container running several processes.

## Decision

Follow the Docker idiom: one node = one container = one main process. A machine running several services is modelled as several nodes on the same host.

## Consequences

Simpler health checks, logs and resource accounting. The VM-like alternative (init + multiple processes) is rejected for now.
