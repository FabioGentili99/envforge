# 0023. Volume lifecycle

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

Environments are immutable ([0006](0006-immutable-environments.md)), but data often isn't disposable: loading a warehouse or a Kafka topic can take a long time. Deleting it on every `down` would make iteration painful.

## Decision

- `volumes:` entries are `source:target[:ro|rw]`. A source starting with `.`, `/`, `~` or a drive letter is a **bind mount** (relative paths resolve against the spec's folder, and the path must exist). Anything else is a **named volume**.
- Named volumes are Docker volumes called `<env>-<name>`, labelled like every envforge resource, created by `up` if missing and **reused** if present.
- `envforge down` **keeps** named volumes and says so. `envforge down --volumes` deletes them.
- A failed `up` removes only the volumes **that run created**, never pre-existing ones.

## Consequences

- This refines ADR-0006: containers and networks are immutable, and named volumes are the explicit place for state that outlives an environment.
- Snapshots (Phase 5) will build on named volumes.
