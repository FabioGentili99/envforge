# 0012. Failure injection through sidecar containers

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

Latency, loss and partitions require `tc` and `iptables` inside a node's network namespace, but catalog and user images don't contain those tools.

## Decision

Run a temporary helper container with `NET_ADMIN` that joins the target's network namespace (`--network container:<id>`) and applies the fault.

## Consequences

Works with any image. Requires netem/iptables support in the host kernel, which Docker Desktop's VM and Raspberry Pi OS provide.
