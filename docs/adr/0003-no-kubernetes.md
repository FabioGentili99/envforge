# 0003. Do not build on Kubernetes

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

User requirement. Kubernetes would also hide the orchestration mechanics the project is meant to teach, and it is too heavy for a Raspberry Pi 3B.

## Decision

Use the Docker Engine API directly. envforge itself is a small, purpose-built orchestrator.

## Consequences

Scheduling, dependency ordering, health waits and teardown have to be written by hand. That is the intended learning value.
