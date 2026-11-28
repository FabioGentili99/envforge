# 0027. State database, history and `envforge doctor`

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

[ADR-0013](0013-state-in-sqlite-with-labels-as-truth.md) chose SQLite for metadata, with Docker labels as the ground truth. This ADR fixes what is stored, how state and reality are reconciled, and how the state schema evolves.

## Decision

- **Location**: `~/.envforge/state.db` (override the folder with `ENVFORGE_HOME`), opened with the pure-Go `modernc.org/sqlite` driver, WAL mode and a busy timeout.
- **Content**: per environment, the status of the last operation (`starting`, `up`, `failed`, `down`), the spec path, the sha256 of its content, and the node names it declared. Plus an append-only `events` table (`up`, `up-failed`, `down`, `reconcile`) with durations and the first line of errors.
- **Best effort**: `up` and `down` record state, but a state error only prints a warning. Environments keep working without the database. A refused `up` (environment already exists) records nothing.
- **Schema evolution**: numbered migrations, tracked with `PRAGMA user_version`. Released migrations are never edited. Opening a database from a newer envforge fails with a clear message.
- **Live view**: `envforge list` combines live resources (grouped by the `envforge.env` label) with recorded metadata: running/degraded/missing, running vs declared nodes, kept volumes, and whether the spec changed since `up`.
- **`envforge doctor`** reports and, with `--fix`, repairs:

  | Situation | Fix |
  |---|---|
  | containers exist, no record | adopt (record as up), never delete |
  | leftovers although the last op was `down` or `failed` | remove containers and network |
  | recorded `up`, no containers | record as down |
  | orphan network | remove it |
  | nodes exited or containers missing | report only (`down` + `up` recreates) |
  | `starting` (up running elsewhere or interrupted) | report only |
  | kept volumes / built images of inactive environments | delete only with `--fix --volumes` / `--fix --images` |

  It also checks the daemon, the API version and buildx.

## Consequences

- Deleting `state.db` loses only history: `doctor --fix` adopts running environments again.
- `doctor` never deletes data without an explicit flag, and never touches an environment that is up.
- A shared in-memory Docker fake (`internal/dockertest`) now backs the tests of the executor and doctor.
