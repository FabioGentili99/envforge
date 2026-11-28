# 0011. Long-lived platform stack independent of environments

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

History must survive environment teardown.

## Decision

Monitoring and the registry have their own lifecycle (`envforge platform up/down`). Every metric and log line carries an `env` label.

## Consequences

History is kept after `down`. Several environments can share one monitoring stack. One more command to learn.
