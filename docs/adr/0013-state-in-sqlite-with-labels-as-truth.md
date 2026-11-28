# 0013. State in SQLite, Docker labels as ground truth

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

envforge needs to remember environments, snapshots and history, but a state file can drift from reality (crashes, manual `docker rm`).

## Decision

SQLite (`~/.envforge/state.db`, via the pure-Go `modernc.org/sqlite`) holds metadata. Live state is always read from Docker through the `envforge.*` labels. `envforge doctor` reconciles state and removes orphans.

## Consequences

State can always be rebuilt. No CGO, so cross-compilation stays trivial.

Detailed in [0027](0027-state-history-and-doctor.md).
