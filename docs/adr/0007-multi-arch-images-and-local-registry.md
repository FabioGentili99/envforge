# 0007. Images, multi-arch builds and a local registry

- **Status**: Superseded by [ADR-0040](0040-build-on-the-target-host.md) (images are built on the host that runs them)
- **Date**: 2026-11-28

## Context

Code is delivered as images. The local host is amd64, and the Raspberry Pi 3B nodes are arm64 (64-bit Raspberry Pi OS).

## Decision

Build with `docker buildx` for the architectures of the hosts a node is placed on. Run a `registry:2` container on the local host as part of the platform stack. Remote hosts pull from it.

## Consequences

- Cross-building arm64 through QEMU emulation is slow. A Pi can be added later as a native remote buildx builder (it is weak, though).
- The Pis' Docker daemons must trust the local registry (insecure-registries entry or TLS).
- Catalog images must be multi-arch.
