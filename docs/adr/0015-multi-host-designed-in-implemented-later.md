# 0015. Multi-host designed in from v1, implemented later

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

The Pis are a goal, but multi-host networking is the riskiest part (see [0009](0009-cross-host-networking.md)).

## Decision

The spec has `hosts:` and `node.host:` from the first version, and every Docker call goes through a per-host client. Only `local` is implemented until Phase 4.

## Consequences

No rewrite when the Pis arrive, and the MVP stays simple.
