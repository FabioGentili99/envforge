# 0035. Partitions and stress inside a node's limits

- **Status**: Accepted
- **Date**: 2026-11-29

## Context

[ADR-0034](0034-chaos-faults.md) introduced self-reverting fault helpers. Two faults were still missing: network partitions between groups of nodes, and resource stress. For stress, the question is *whose* resources: load anywhere on the host only hurts a node indirectly, while a real "this service is short of CPU or memory" needs the load to count against the node's own `resources` limits.

## Decision

- **`chaos partition <nodes> [<other-nodes>]`**: one helper per node of the first group, in that node's network namespace. It drops every packet to and from the IP addresses of the other group (iptables `INPUT` and `OUTPUT` DROP in an `ENVFORGE_PARTITION` chain). Dropping on one side blocks both directions, so the other group needs no helpers. Without a second group, the first is cut off from every other node. A partition is all or nothing: if one helper fails, the ones already started are reverted.
- **`chaos stress <node> --cpu N --memory SIZE`**: the agent starts N busy CPU workers and allocates SIZE of memory, touching every page so it is really resident. The helper is created with `--cgroup-parent /docker/<node container id>`, which makes its cgroup a child of the node's. A spike on Docker Desktop (cgroup v1, cgroupfs driver) confirmed the effect. Two CPU workers under a node limited to 0.5 CPUs together got 0.5. The node's memory+swap limit applied to the helper, which was OOM-killed at the limit while the node survived.
- **`--neighbor`**: stress runs beside the node with no limits, a noisy neighbour that loads the whole host. This is for hosts where nesting isn't possible: on cgroup v2 a cgroup with processes can't have child cgroups with controllers, and systemd-managed scopes refuse it. That covers Raspberry Pi OS (Phase 4). Without the flag, a failed nested start suggests it.

## Consequences

- Stress produces the symptoms of an undersized node, using the metrics the platform already shows: CPU throttling, slower responses, swapping and OOM kills. Measured on the ETL example: 2 CPU workers in the processor (0.5 CPU) kept its cgroup at the cap, throttled in 100% of periods, and tripled its flush p95 (48 → 145 ms). 600 MiB in Kafka (1 GiB) raised its working set to 919 MiB and swapped 135 MiB of Kafka's own memory out.
- Partitions use the IPs the nodes have when the fault starts. A node restarted during a partition may get a new address and slip through. Node names are not used, because iptables would resolve them only once anyway.
- Investigating a CPU spike during a stress test revealed that the catalog Kafka health check (`kafka-broker-api-versions.sh`) started a JVM every 3 seconds. That took 1–2 cores for a moment each time, throttled the broker in 20–30% of periods, and was the real cause of the earlier CPUThrottled alerts on Kafka. The template now checks the port with `nc -z`. Kafka is healthy after about 8s instead of about 17s, and throttling went to 0.
