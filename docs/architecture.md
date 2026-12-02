# Architecture

> Status: **Draft**. Design decisions are recorded as ADRs in [`docs/adr/`](adr/README.md).
> This document describes *what* envforge is and *how* it fits together. The ADRs explain *why*.

## 1. Vision

envforge is a tool for a single user that builds **reproducible, multi-node test environments for distributed systems**
on a local machine plus a few Raspberry Pi devices on the home LAN.

The user describes an environment (nodes, resources, software, networking) in a YAML file and envforge:

1. builds the images for each node (from git repos or a catalog of ready-made services),
2. creates the nodes as containers across the available hosts,
3. connects them so every node reaches every other by name (one network per host, port-routed between hosts),
4. starts them in dependency order and waits until they are healthy,
5. monitors them (metrics, logs, alerts) and keeps the history after teardown,
6. lets the user inject failures (latency, packet loss, partitions, crashes) to test resilience.

Primary goal: **learning**. Clear, understandable internals matter more than covering every edge case.

### Target scenarios

| Scenario | Example topology |
|---|---|
| Data engineering | 2 data sources → Kafka → stream processor → Postgres/ClickHouse |
| Microservices | API gateway → 3 to 5 services → DB + cache + message queue |
| Web apps | reverse proxy → app replicas → DB, plus a load generator |

## 2. Requirements

### 2.1 Functional

| ID | Requirement |
|---|---|
| F1 | User chooses the number of nodes and each node's config (CPU, memory, base OS, packages, software) |
| F2 | Nodes are **containers**. A full VM per node is not required |
| F3 | Nodes run on the **local host** and on **local Raspberry Pi devices** |
| F4 | Environments are defined in **declarative YAML** (source of truth) and used through a **CLI and a Web UI** |
| F5 | No live changes: an environment is created and destroyed as a whole (`up` / `down`) |
| F6 | **Snapshots** (save/restore an environment) and **blueprints** (reusable templates) |
| F7 | Node software mainly comes from **public git repos** and a **catalog of ready-made services** |
| F8 | Code is delivered **built as images** |
| F9 | Start ordering with **dependencies and health checks** |
| F10 | **Uniform DNS names** on every host: flat network within a host, port-routed across hosts ([ADR-0009](adr/0009-cross-host-networking.md)) |
| F11 | **Port exposure** to the host / LAN |
| F12 | Monitoring: node metrics (uptime, CPU, RAM, disk, net I/O) and **service-level metrics** |
| F13 | **Centralized logs** |
| F14 | **Alerts**, and **historical data** kept after an environment is destroyed |
| F15 | **Failure injection**: kill/pause nodes, latency, packet loss, network partitions |

### 2.2 Non-functional

| ID | Requirement |
|---|---|
| N1 | Single user, no authentication |
| N2 | **Not** built on Kubernetes |
| N3 | Reuse existing tools for observability |
| N4 | Runs on Windows 11 Home with **Docker Desktop** (WSL2) and on **Raspberry Pi 3B** (64-bit Raspberry Pi OS) |
| N5 | Budget: local host 12 cores / 16 GB RAM / 500 GB disk. Each Pi 3B: 4 cores / **1 GB RAM**. The monitoring stack must stay small (target ≤ 1.5 GB RAM on the host, ≤ 150 MB per Pi) |
| N6 | Every resource envforge creates is traceable (labels), so state can always be rebuilt and cleaned up |
| N7 | Distributed as a **single binary** (catalog, blueprints, platform configs embedded) |
| N8 | Public open-source project: conventional layout, MIT license, CI, documented decisions |

## 3. System overview

```
 ┌──────────────────────────── Control machine (Windows host) ────────────────────────────┐
 │                                                                                         │
 │ envforge.yaml ─► envforge CLI ◄──► Web UI (embedded, localhost)                         │
 │                    │                                                                    │
 │        ┌───────────┴─────────────────────────────────────────────┐                      │
 │        │                      Core engine                        │                      │
 │        │  Spec loader → Validator → Planner → Executor           │                      │
 │        │  State store (SQLite)       Catalog / Blueprints        │                      │
 │        └───┬──────────────┬──────────────┬───────────────┬───────┘                      │
 │            ▼              ▼              ▼               ▼                              │
 │      Image builder   Host manager   Network manager   Chaos engine                      │
 │      (buildx, multi- (Docker API    (network, DNS,    (netem / iptables                 │
 │       arch, git)      per host)      ports)            sidecars, kill/pause)            │
 │            │              │                                                             │
 │            ▼              │        ┌─────────── Platform stack (long-lived) ──────────┐ │
 │      Local registry ◄─────┼────────┤ Prometheus · Alertmanager · Loki · Grafana       │ │
 │                           │        └──────────────────────────▲───────────────────────┘ │
 └───────────────────────────┼───────────────────────────────────┼─────────────────────────┘
                             │ Docker API (local socket / SSH)   │ metrics + logs
          ┌──────────────────┼───────────────────┬───────────────┴───────────┐
          ▼                  ▼                   ▼                           │
   ┌─────────────┐    ┌─────────────┐     ┌─────────────┐                    │
   │ Host: local │    │ Host: pi-1  │     │ Host: pi-2  │   each host runs:  │
   │  node A     │    │  node C     │     │  node E     │   cAdvisor,        │
   │  node B     │    │  (light)    │     │  (light)    │   node_exporter,   │
   │  agents ────┼────┼─ agents ────┼─────┼─ agents ────┼── Grafana Alloy ───┘
   └─────────────┘    └─────────────┘     └─────────────┘
          └────────── per-host bridges, port-routed between hosts (names resolve everywhere)─────────┘
```

## 4. Components

| Component | Package | Responsibility |
|---|---|---|
| **CLI** | `internal/cli` | Commands: `validate`, `plan`, `up`, `down`, `status`, `logs`, `exec`, `chaos`, `snapshot`, `blueprint`, `host`, `platform`, `ui`, `doctor`, `version` |
| **Web UI** | `internal/ui` | Served by `envforge ui` on localhost. Topology graph, node status, YAML editor (form + raw), Grafana links. Reads and writes YAML and never holds extra state |
| **Spec** | `internal/spec` | YAML model, `${VAR}` interpolation from `.env`, JSON Schema validation, semantic checks (references, cycles, port clashes, per-host resource budget) |
| **Planner** | `internal/planner` | Turns a spec into an ordered action plan (build → network → volumes → nodes in topological order → monitoring registration). `envforge plan` prints it |
| **Executor** | `internal/executor` | Runs the plan: parallel where possible, sequential along dependencies, waits for health checks, rolls back on failure. Spans hosts: one Docker client per host, containers routed by their `envforge.host` label ([ADR-0039](adr/0039-multi-host-environments.md)) |
| **State** | `internal/state` | SQLite at `~/.envforge/state.db` (`ENVFORGE_HOME`): last status, spec hash, declared nodes and an event history. Docker labels are the ground truth ([ADR-0027](adr/0027-state-history-and-doctor.md)) |
| **Doctor** | `internal/doctor` | Checks Docker/buildx and reconciles recorded state with live resources; `--fix` repairs safely |
| **Docker fake** | `internal/dockertest` | In-memory implementation of the Docker API subset, shared by unit tests |
| **Host manager** | `internal/host` | `local` (Docker Desktop) plus remote hosts from `~/.envforge/hosts.yaml`, reached with `ssh <target> docker system dial-stdio`; ordered fallback addresses; host facts ([ADR-0037](adr/0037-remote-hosts.md)). `host bootstrap` deploys the monitoring agent ([ADR-0041](adr/0041-host-agents.md)) |
| **Image builder** | `internal/build` | Builds `build:` nodes with `docker buildx` from public git repos or local folders ([ADR-0025](adr/0025-builds-via-docker-buildx.md)). Nodes on remote hosts are built on that host over ssh, natively for its platform ([ADR-0040](adr/0040-build-on-the-target-host.md)) |
| **Catalog** | `internal/catalog` + `catalog/` | Loads service templates (built-in + `~/.envforge/catalog`) and expands `service:` nodes into image nodes ([ADR-0024](adr/0024-catalog-template-format.md)). Exporters and dashboards come in Phase 2 |
| **Network manager** | `internal/network` | Shared network, DNS names, published ports |
| **Experiments** | `internal/experiment` | Runs experiment files: steady state, faults, hypothesis, recovery; reports ([ADR-0036](adr/0036-experiments-as-code.md)) |
| **Snapshots** | `internal/snapshot` | Save/restore named volumes on every host through the Docker archive API ([ADR-0043](adr/0043-snapshots.md)) |
| **Web UI** | `internal/ui`, `web/` | `envforge ui`: embedded single-page app and a JSON + server-sent events API on localhost ([ADR-0044](adr/0044-web-ui.md)); actions run envforge's own commands as jobs ([ADR-0045](adr/0045-ui-actions.md)) |
| **Chaos engine** | `internal/chaos` | Fault injection through self-reverting helper containers: latency, loss, partition, stress, pause, kill, restart, heal ([ADR-0034](adr/0034-chaos-faults.md), [ADR-0035](adr/0035-partition-and-stress.md)) |
| **Labels** | `internal/labels` | The `envforge.*` labels put on every Docker resource, and the matching filters |
| **Monitor** | `internal/monitor` | Client side of the platform: reads log history from Loki (`envforge logs` for removed environments). Attaches the platform's Alloy to environment networks so service metrics are scraped ([ADR-0031](adr/0031-service-metrics.md)). Reads active alerts from Alertmanager |
| **Platform** | `internal/platform` + `platform/` | The monitoring stack as an embedded envforge spec, copied to `~/.envforge/platform` and run by the executor ([ADR-0028](adr/0028-platform-as-an-environment.md)). Includes Loki + Alloy for logs ([ADR-0029](adr/0029-centralized-logs.md)); Alertmanager comes later in Phase 2, the registry in Phase 4 |

## 5. Environment spec (YAML)

The default file name is `envforge.yaml`, the same convention as `docker-compose.yaml`.
Runnable examples live in [`examples/`](../examples/README.md). The target spec showing planned features (multi-host, alerts, generated images) is [`docs/vision/etl-pipeline.yaml`](vision/etl-pipeline.yaml). The editor schema is [`schema/envforge.schema.json`](../schema/envforge.schema.json).

A node runs on `local` (the machine running envforge) unless it names a registered remote host with `host: pi1` ([ADR-0038](adr/0038-node-placement.md)). Placement is checked before anything starts: the host exists, remote nodes declare memory and fit the host's budget, and nodes reached from another host publish their ports with the same number.

There are three ways to define a node:

| Key | Meaning |
|---|---|
| `build:` | `git` or `path`, plus optional `ref`, `dir`, `dockerfile`, `args`: a public git repo or a local folder with a Dockerfile, built as an image |
| `service:` | Template from the [catalog](../catalog/README.md) (e.g. `kafka`, `postgres`), with optional `version` and `params`. Expanded to an `image:` node before planning |
| `image:` | Either an image reference (`nginx:1.27`) or `{ base, packages, runtimes }`, from which envforge generates a Dockerfile |

Placement uses `host:` (default `local`). Resource limits use `resources: { cpus, memory }`.

Other node fields: `command`, `env`, `ports`, `volumes` (named volumes or bind mounts, [ADR-0023](adr/0023-volume-lifecycle.md)),
`dependsOn` and `healthcheck` ([ADR-0021](adr/0021-readiness-and-dependency-scheduling.md)).
Field names are camelCase ([ADR-0019](adr/0019-camelcase-spec-fields.md)). String values may use
`${VAR}` / `${VAR:-default}`, resolved from the shell and from a `.env` file next to the spec ([ADR-0022](adr/0022-variable-interpolation.md)).

Every Docker resource gets these labels:
`envforge.managed=true`, `envforge.env=<name>`, `envforge.node=<name>`, `envforge.host=<host>`.

## 6. `envforge up` flow

1. **Load & validate** the spec (schema, references, cycles, ports, per-host CPU/RAM budget, image architecture vs host).
2. **Plan**: refuse if the environment already exists (environments are immutable).
3. **Build**: clone repos and build images in parallel for the architectures of the target hosts; push to the local registry.
4. **Network**: create the shared network and volumes.
5. **Start nodes** in topological order of `dependsOn`; wait for each node's health check before starting its dependents.
6. **Register monitoring**: connect the platform's Alloy to the environment network; nodes with `metrics:` (and catalog exporters, added at expansion) are discovered through their labels ([ADR-0031](adr/0031-service-metrics.md)).
7. **Report**: node table, endpoints/ports, Grafana dashboard link.

On failure the executor puts the failing node's last log lines into the error, then tears down everything it created. `--keep-on-failure` keeps it for debugging. `down` stops nodes gracefully in reverse dependency order, read from the `envforge.depends-on` labels ([ADR-0030](adr/0030-graceful-ordered-shutdown.md)).

## 7. Observability

| Concern | Tool |
|---|---|
| Container metrics (CPU, RAM, net I/O, disk I/O, uptime) | cAdvisor (one per host) |
| Host metrics (incl. Pi temperature / throttling) | node_exporter (one per host) |
| Service metrics | Exporters declared by catalog templates |
| Metrics storage + alert rules | Prometheus (`file_sd`, 15-day retention) |
| Logs | Grafana Alloy (per host, Docker API) → Loki, 15-day retention; `envforge logs` falls back to Loki for removed environments |
| Alerts | Prometheus rules (unit-tested with promtool) → Alertmanager (no notifications); read by `envforge alerts`, `list`, `status` and Grafana ([ADR-0032](adr/0032-alerts.md)) |
| Dashboards | Grafana, auto-provisioned: environment overview, PostgreSQL, Kafka, Redis, ETL pipeline; generated by `tools/grafana/dashboards.py` ([ADR-0033](adr/0033-generated-dashboards.md)) |

The platform stack runs on the local host, **independently of environments** (`envforge platform up`). It is itself an envforge environment named `platform` ([ADR-0028](adr/0028-platform-as-an-environment.md)). Container metrics need no registration: cAdvisor sees every container and Prometheus turns the `envforge.env` / `envforge.node` container labels into `env` / `node` labels.
Every metric and log line carries an `env` label, so history survives `envforge down`.

## 8. Failure injection

Every fault runs in a helper container that reverts it after `--duration` (default 1m) or when stopped ([ADR-0034](adr/0034-chaos-faults.md)):

| Command | Mechanism |
|---|---|
| `chaos kill / pause <node>` | `docker kill` / `docker pause` from a `docker:cli` helper, undone after the duration |
| `chaos restart <node>` | Docker API (graceful stop + start) |
| `chaos latency <node> 200ms --jitter 50ms` | transparent TCP proxy in a helper sharing the node's network namespace (iptables REDIRECT); Docker Desktop's kernel has no netem |
| `chaos loss <node> 10` | iptables `statistic` DROP (helper) |
| `chaos partition <a,b> [<c,d>]` | iptables DROP to and from the other group's IPs, in each first-group node's namespace ([ADR-0035](adr/0035-partition-and-stress.md)) |
| `chaos stress <node> --cpu 2 --memory 256Mi` | CPU workers and resident memory in a helper inside the node's cgroup, counted against its limits; `--neighbor` loads the host instead |
| `chaos heal [<node>]` | stops the helpers (each reverts its fault), starts nodes that are down |

Faults appear as annotations on the dashboards (from the helpers' log lines in Loki) and in `envforge history`.

**Experiments** (`envforge experiment run <file>`, [ADR-0036](adr/0036-experiments-as-code.md)) combine them with PromQL checks: steady state before, a hypothesis during the faults (`always` or `eventually`), and a bounded recovery after healing, with a pass/fail report.

## 9. Snapshots & blueprints

- **Blueprint**: a parameterized `envforge.yaml` in [`blueprints/`](../blueprints/README.md), e.g. `envforge blueprint new etl-pipeline --param sources=2`.
- **Snapshot**: `docker commit` of each node + tar archive of each named volume + a copy of the spec, under `~/.envforge/snapshots/<env>/<id>`. These are crash-consistent only (no in-memory state).

## 10. Hardware notes

| Host | Specs | Suitable for |
|---|---|---|
| local (Windows 11, Docker Desktop) | 12 cores, 16 GB | Kafka, Spark/Flink, databases, platform stack. Everything heavy |
| pi-1, pi-2 (Raspberry Pi 3B, 64-bit OS) | 4× Cortex-A53, 1 GB, 100 Mbit Ethernet | Light nodes: data generators, small Go/Python services, Redis, Nginx. **Not** Kafka, JVM services or Postgres under load |

The validator enforces a per-host memory budget. On a Pi 3B about **700 MB** is left for nodes after the OS and agents.
