# 0009. Cross-host networking

- **Status**: Accepted (option 5)
- **Date**: 2026-11-28

## Context

Nodes on different hosts (Windows PC + Raspberry Pis) must be able to talk to each other by name.
Docker bridge networks are single-host. The local host runs **Docker Desktop**, whose engine sits inside a VM behind NAT,
which makes it hard to reach directly from LAN peers.

## Options

1. **Docker Swarm overlay** with `--attachable`, used only for networking. A true flat network with cross-host DNS.
   Docker Desktop's NAT very likely breaks the VXLAN data plane (4789/udp).
2. **Docker Engine inside WSL2** with `networkingMode=mirrored`, used instead of Docker Desktop, combined with option 1.
3. **WireGuard mesh** + per-host bridges + a DNS server driven by envforge. Flat, independent of Docker Desktop, the most work.
4. **macvlan** on the LAN: no cross-host Docker DNS, doesn't work over Wi-Fi. Discarded.
5. **Per-host bridges + published ports ("port-routed" networking)**. Not flat:
   - Each host has its own bridge network. Nodes on the same host talk directly, resolved by Docker's DNS.
   - Ports a node offers to other hosts are published on the host with the **same number** (`9092:9092`).
   - envforge injects `extra_hosts` entries into every node, so a remote node's name resolves to **its host's LAN IP**.
     The address `kafka:9092` then works identically on every host. A node can also advertise its own name
     (e.g. Kafka `advertised.listeners=kafka:9092`), and every client can reach it.

## Analysis of option 5

| Aspect | Effect |
|---|---|
| Implementation | Very simple: plain bridge networks + port publishing + generated `extra_hosts`. No Swarm, VXLAN or VPN |
| Docker Desktop | Works as-is: published ports are reachable from the LAN (Windows Firewall rule needed), and containers can reach LAN IPs outbound |
| Spike risk | Low, replacing the riskiest item of Phase 4 |
| Port uniqueness | A port used across hosts must be unique **per host**: two `postgres:5432` on the same Pi can't both serve remote clients. The validator enforces this |
| Port declaration | Nodes reached from other hosts must declare their ports. Dynamic or random ports (e.g. Spark executors, some RPC frameworks) don't work across hosts without pinning them in config |
| Self-advertised IPs | Systems that gossip their **own container IP** (Cassandra, Consul, Akka/Raft clusters) send an unreachable 172.x address. They must be configured to advertise their name or the host IP (envforge injects `ENVFORGE_NODE_NAME` and `ENVFORGE_HOST_IP`). Alternative on the Pis: `network_mode: host` |
| Chaos | Latency/loss per node: unchanged (netem in the node's namespace). Partitions: rules match host IP + port instead of container IP. Still per-node, slightly less precise |
| Realism | Close to how many real deployments work (services on hosts, reached through host:port). Not a flat L3 network |
| Requirement F10 | Relaxed to: "uniform DNS names on every host. Flat within a host, port-routed across hosts" |

## Decision

Accepted:

- Implement **option 5** as the multi-host network driver in Phase 4, behind the `network.Driver` interface.
- Single-host environments keep using a plain bridge network (identical behaviour).
- A flat driver (option 1+2 or 3) remains a possible future driver for systems that need it, and gets a new ADR if pursued.

## Consequences

- Phase 4 no longer depends on solving Docker Desktop's NAT.
- The spec gains per-node `ports` semantics for cross-host access. The validator checks per-host port uniqueness and that every cross-host dependency targets a declared port.
- The PC and the Pis need stable LAN IPs (DHCP reservation), and the Windows Firewall must allow the published ports.
