# Changelog

All notable changes to this project are documented in this file.
The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Fixed
- A host address that resolves to no IPv4 address is reported clearly, instead of with a trailing `<nil>`.

## [1.0.0] - 2026-12-03

The first release. envforge turns one YAML file into a running multi-node environment, on your computer
and on Raspberry Pis, with monitoring, chaos testing, experiments and a web UI. Start with the
[user guide](docs/guide/README.md).

### Environments
- `envforge.yaml` (`apiVersion: envforge/v1`) is parsed strictly: unknown fields are errors, and every
  problem is reported at once. It has a JSON Schema for editor completion (`envforge schema`).
- Nodes come from an image, a catalog `service`, or a `build` from a local folder or a public git
  repository (BuildKit, `.dockerignore`, build args).
- Nodes have `env`, `command`, `entrypoint`, CPU and memory `resources`, `ports`, `volumes` and a
  `healthcheck`.
- Named volumes survive `down`; `down --volumes` deletes them. Bind mounts are resolved relative to the spec.
- `${VAR}` and `${VAR:-default}` come from the shell or a `.env` file next to the spec.
- `dependsOn` starts nodes in waves once their dependencies are healthy, and reports cycles with their path.
- A failed `up` rolls back and shows the failing node's last log lines.
- `down` stops nodes gracefully in reverse dependency order.
- Commands: `validate`, `plan`, `build`, `up`, `down`, `status`, `logs`, `exec`, `list`, `history`,
  and `doctor` (checks the setup and finds or fixes leftovers).
- Service catalog: Kafka (KRaft), PostgreSQL, Redis and nginx, with health checks, volumes and Prometheus
  exporters. Add your own templates in `~/.envforge/catalog` (`envforge catalog list|show`).
- Blueprints: `envforge init etl-pipeline|microservices|web-app` copies a runnable starter project.
- Snapshots: `envforge snapshot save|restore|list|delete` copies an environment's named volumes on every
  host. A save while running is crash-consistent (nodes are paused); a save after `down` is clean.

### Observability
- `envforge platform up|down|status` starts a shared monitoring platform: Prometheus, Loki, Grafana,
  Alertmanager, cAdvisor, node-exporter and Alloy. Metrics and logs are kept for 15 days and remain
  available after `down`.
- Dashboards: environment overview (nodes, resources, throttling, network, service metrics, logs,
  alerts, hosts), PostgreSQL, Kafka (consumer lag), Redis, and the ETL pipeline.
- `logs` reads from Loki once an environment is down (`--history`, `--since`).
- Your services' Prometheus metrics are collected automatically (`metrics: {port: 8000}`), labelled with
  `env` and `node`.
- Ten alert rules, among them NodeDown, MemoryNearLimit, KafkaConsumerLagGrowing and HostTemperatureHigh,
  shown by `envforge alerts`.

### Chaos and experiments
- `envforge chaos latency|loss|partition|pause|kill|stress|restart`, plus `list` and `heal`. Faults
  revert themselves after their duration (default 1 minute) and appear as annotations on the dashboards.
- Network faults don't need `tc netem`: latency goes through a transparent TCP proxy, and loss and
  partitions use iptables. They work on Docker Desktop.
- `envforge experiment run|validate`: a steady state, faults, and checks during and after them, as YAML.
  Each run ends with a PASSED, FAILED or ABORTED verdict and a JSON report. Faults are always healed.

### Raspberry Pis and other hosts
- `envforge host add|list|check|remove` registers Linux hosts running Docker, reached over SSH. A host
  can have several SSH addresses, tried in order (e.g. Ethernet, then Wi-Fi).
- `host check` reports Docker, architecture, memory and cgroups, and warns about anything that limits envforge.
- `host: pi1` places a node on a host. Placement checks run before anything starts: memory budgets per
  host, and cross-host ports.
- Nodes find each other by name across hosts.
- Images of remote nodes are built on their host, natively for its architecture.
- `logs`, `exec`, chaos and snapshots work on remote nodes.
- `envforge host bootstrap` installs a monitoring agent on a host: container and host metrics, logs,
  temperature and CPU frequency.

### Web UI
- `envforge ui` serves a local web UI with:
  - an interactive topology, with one lane per host and live state, health and faults;
  - node details and live logs;
  - alerts, faults, snapshots and history, with links to Grafana.
- Actions: up, down, restart, chaos and heal, and running experiments. They run envforge's own commands
  as cancellable jobs with live output, and each confirmation shows the equivalent command.
- A spec editor validated as you type, with Save and Save & restart.
- It listens on localhost only and is protected against DNS rebinding and cross-site requests.
  `--read-only` turns actions off.

### Platforms
- Binaries for Windows, Linux and macOS, on amd64 and arm64, with SHA-256 checksums. Each binary
  contains the catalog, the platform configuration, the blueprints and the web UI.
- Tested on Windows 11 with Docker Desktop. The Linux binaries were run in containers on amd64 and arm64.
  macOS builds are untested.

### Known limitations
- Multi-host is tested against a containerized stand-in for a Raspberry Pi; a real Raspberry Pi 3B
  hasn't been tested yet.
- Partitions only work between nodes on the same host.
- Latency is TCP-only and delays a node's responses.
- On cgroup v2 hosts, `chaos stress` runs beside the node (`--neighbor`).
- After registering the first remote host, restart the platform so it accepts connections from the network.

The reasoning behind each design choice is recorded in [docs/adr](docs/adr/README.md).

[Unreleased]: https://github.com/FabioGentili99/envforge/compare/v1.0.0...HEAD
[1.0.0]: https://github.com/FabioGentili99/envforge/releases/tag/v1.0.0
