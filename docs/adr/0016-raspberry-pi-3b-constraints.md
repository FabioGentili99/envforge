# 0016. Raspberry Pi 3B hardware constraints

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

The available Pis are Raspberry Pi 3B: 4x Cortex-A53, **1 GB RAM**, 100 Mbit Ethernet (over USB 2.0), and 2.4 GHz Wi-Fi only.

## Decision

- Require **64-bit Raspberry Pi OS (Lite)**, so images are `linux/arm64` only. No 32-bit armv7 support.
- The validator reserves about 300 MB per Pi for the OS and agents and rejects specs that exceed the remainder (~700 MB).
- Heavy services (Kafka, JVM, Spark/Flink, loaded databases) stay on the local host. Catalog templates declare a `minMemory`, so the validator can warn.
- Pis should use wired Ethernet whenever possible.

## Consequences

The Pis act as "edge" or source nodes in the scenarios. Their slow network and CPU are a useful realistic constraint for distributed tests.
