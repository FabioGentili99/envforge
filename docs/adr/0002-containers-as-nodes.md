# 0002. Nodes are Docker containers

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

OS diversity is only needed at the userland/distro level. The local host (16 GB RAM) and the Pis (1 GB) must run many nodes, so nodes have to be light.

## Decision

Every node is a Docker container. "OS" means the base image (Ubuntu, Debian, Alpine, ...). CPU and memory limits use cgroups.

## Consequences

- Fast startup, low overhead, CPU/RAM limits come built in.
- All nodes share the host kernel, so different kernels or Windows nodes are impossible. A VM provider could be added later behind the host interface.
