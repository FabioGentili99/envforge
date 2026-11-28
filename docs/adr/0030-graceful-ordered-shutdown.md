# 0030. Graceful shutdown in reverse dependency order

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

With centralized logs in place, the logs of a removed ETL environment showed three problems:

1. `envforge down` force-removed containers, so every process got SIGKILL. The stream processor never logged its `stopped` line and never flushed its last batch.
2. After switching to `docker stop`, all nodes stopped in parallel. Kafka shut down while the processor was still leaving its consumer group. The `LeaveGroup` request never arrived, the dead member stayed in the group, and on the next `up` (same Kafka volume) the broker waited for the member's session to expire before assigning partitions. Because every test run was shorter than the 45s session timeout, the processor processed nothing at all, run after run.
3. When a node crashed during `up`, the error said `see: envforge logs <node>`, but the rollback had already removed the container and its logs.

## Decision

- **Graceful stop**: `down` stops running containers with `docker stop` (SIGTERM, then SIGKILL after the container's stop timeout, 10s by default) before removing them. The rollback of a failed `up` still kills right away, because it cleans up something that never worked, often after Ctrl+C.
- **Reverse dependency order**: every container carries an `envforge.depends-on` label with its dependencies. `down` rebuilds the graph from the labels (it still works without the spec, [ADR-0013](0013-state-in-sqlite-with-labels-as-truth.md)), computes the start waves ([ADR-0021](0021-readiness-and-dependency-scheduling.md)) and stops them in reverse. Nodes within a wave stop in parallel. Containers without the label (created by an older envforge) stop together.
- **Failure logs**: when a node exits or turns unhealthy during `up`, the executor appends the node's last 15 log lines to the error before rolling back.

## Consequences

- A clean `down` lets consumers commit offsets and leave their groups, and producers flush. The ETL processor resumes immediately on the next `up`.
- `down` takes longer: the sum of the slowest node per wave, typically 1 to 3 seconds, and at most 10 seconds per wave.
- A crash (not a `down`) still leaves a dead consumer group member behind. The ETL processor uses a 10s `session.timeout.ms` to bound that wait. The example README explains it.
