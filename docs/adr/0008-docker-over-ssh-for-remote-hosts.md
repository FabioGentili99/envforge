# 0008. Manage remote hosts through the Docker API over SSH

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

The Raspberry Pis need to run nodes. A custom agent is more code to write and deploy and consumes RAM on 1 GB devices.

## Decision

Pis run plain Docker Engine. envforge connects to them through `ssh://user@host` (supported by the Docker SDK). No custom envforge agent.

## Consequences

Needs only Docker and SSH key access. A custom agent remains possible later if a need appears.
