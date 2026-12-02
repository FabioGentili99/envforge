# Changelog

All notable changes to this project are documented in this file.
The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- Project structure, architecture document and ADRs 0001 to 0018.
- Phase 0: `envforge validate`, `up`, `down`, `status`, `version` commands (cobra CLI).
- `envforge.yaml` v1 draft: `name`, `nodes[].name/image/command/env/resources` with strict parsing,
  validation that reports every error at once, and Kubernetes-style memory units.
- Single-host executor: per-environment bridge network with DNS by node name, CPU/memory limits,
  `envforge.*` labels, image pull on demand, automatic rollback on failure (`--keep-on-failure` to disable).
- `examples/hello-dns`.
- Phase 1: `dependsOn` with dependency-driven parallel startup, `healthcheck` (Docker HEALTHCHECK with
  fast defaults), fail-fast on exit/unhealthy, `up --timeout`, cycle detection with the cycle path.
- `ports` (`8080`, `8080:80`, `127.0.0.1:8080:80`, `/udp`) with host-port conflict detection.
- `envforge plan` (dependency waves), `envforge logs` (multi-node, `--follow`, `--tail`), `envforge exec`.
- `status` shows health and published ports.
- Images are pulled in parallel before anything is created.
- ADRs 0019 (camelCase spec fields), 0020 (exec via docker CLI), 0021 (readiness and scheduling).
- `examples/hello-deps`.
- `${VAR}` / `${VAR:-default}` interpolation from the shell and a `.env` file next to the spec,
  applied after parsing; bare `$VAR` in shell snippets is left alone (ADR-0022).
- `volumes`: named volumes (`<env>-<name>`, reused across `up`, kept by `down`) and bind mounts
  resolved relative to the spec; `envforge down --volumes`; `plan` lists volumes (ADR-0023).
- A failed `up` removes only the volumes it created.
- Service catalog: `service:` + `version` + `params` expand to a full node from a template; user fields
  override template fields (ADR-0024). Built-in templates: kafka (KRaft), postgres, redis, nginx.
- `envforge catalog list` and `envforge catalog show <service>`; user templates in `~/.envforge/catalog`.
- `plan` shows the catalog service and version of each node.
- `examples/catalog-tour`.
- `build:` nodes built with `docker buildx` from public git repos (`git`, `ref`, `dir`) or local folders
  (`path`), with `dockerfile` and build `args`; images tagged `envforge/<env>-<node>:latest` (ADR-0025).
- Builds and pulls run in parallel before any resource is created; a failed build shows the tail of its output.
- `envforge build [node...]` streams the full build output; `plan` lists pulls and builds.
- `examples/build-demo`.
- JSON Schema for `envforge.yaml` (`schema/envforge.schema.json`) with descriptions, examples and
  cross-field rules; `envforge schema` prints it; examples carry a `yaml-language-server` modeline (ADR-0026).
- Tests keep the schema in sync with the Go spec types and validate every example against it.
- State database (`~/.envforge/state.db`, pure-Go SQLite, versioned migrations): last status, spec
  hash, declared nodes and an event history, recorded by `up`/`down` on a best-effort basis (ADR-0027).
- `envforge list` (alias `ls`): every environment with live status, running/declared nodes, kept
  volumes and whether its spec changed since `up`.
- `envforge history`: past up/down operations with durations and errors.
- `envforge doctor [--fix [--volumes] [--images]]`: checks Docker and buildx, detects untracked,
  leftover, degraded and stale environments, orphan networks, kept volumes and built images.
- `internal/dockertest`: shared in-memory Docker fake for unit tests.
- `examples/etl-pipeline`: runnable near-real-time ETL (Python order and sensor sources → Kafka →
  windowed aggregation → Postgres), built from local folders, with lag and delivery experiments.
- Every example is validated (including catalog expansion and local paths) by the CLI tests.
- Phase 2: `envforge platform up|down|status`: a long-lived monitoring platform (cAdvisor, node_exporter,
  Prometheus with 15-day retention, Grafana) defined as an embedded envforge spec and run by the
  executor (ADR-0028). Metrics carry `env` and `node` labels, so history outlives `envforge down`.
- Grafana "Environment overview" dashboard: nodes, age, CPU, memory, network, CPU throttling, memory
  against the limit, host CPU/memory/disk, CPU per environment.
- `envforge up` prints the dashboard link of the environment when the platform is running.
- Centralized logs: Loki (15-day retention) and Grafana Alloy in the platform; every envforge container's
  logs are labelled `env`, `node`, `stream` (ADR-0029). The dashboard has a logs row: log and error lines
  per node and a searchable logs panel.
- `envforge logs` reads from Loki for environments that are not running, so logs survive `down`;
  `--history` forces Loki, `--since` sets the lookback.
- When a node exits or turns unhealthy during `up`, the error shows its last log lines (the rollback
  removes the container).
- Containers carry an `envforge.depends-on` label.
- Service metrics (ADR-0031): `metrics: {port, path}` on a node declares a Prometheus endpoint; the platform's
  Alloy discovers it through `envforge.metrics.*` container labels, scrapes it every 10s and remote-writes
  to Prometheus with `env`/`node` labels. `up` and `platform up` attach Alloy to environment networks.
- Catalog templates can declare an `exporter:`, added as node `<node>-exporter` (skip with
  `params: {exporter: "false"}`). Built in: postgres_exporter, kafka-exporter (consumer lag), redis_exporter.
- `examples/etl-pipeline`: the sources and the processor expose Prometheus metrics (events produced and
  processed, upserts, flush duration, end-to-end latency).
- Dashboard: "Scrape targets" table (up, scrape time, series per node).
- `plan` shows each node's metrics endpoint.
- Alerts (ADR-0032): Alertmanager in the platform (no notifications) and 9 default rules: NodeDown,
  MemoryNearLimit, CPUThrottled, ScrapeTargetDown, PostgresDown, RedisDown, KafkaConsumerLagGrowing,
  HostMemoryHigh, HostDiskAlmostFull, with promtool unit tests (`make test-rules`, also in CI).
- `envforge alerts [--env] [-v]`; `envforge list` shows an ALERTS column and `envforge status` a footer
  when alerts fire. The dashboard has an Alerts table; Grafana gets an Alertmanager datasource.
- Grafana dashboards for PostgreSQL, Kafka (lag per group, topic and partition), Redis and the ETL pipeline,
  linked to each other and to the environment overview, keeping the selected environment.
- `tools/grafana/dashboards.py` generates every dashboard (ADR-0033); `make dashboards`, checked in CI.
- Phase 3: `envforge chaos latency|loss|pause|kill|restart|list|heal` (ADR-0034). Every fault is a helper
  container that reverts it after `--duration` (default 1m, 0 = until healed) or when stopped; `down`
  reverts active faults first. Latency uses a transparent TCP proxy (Docker Desktop's kernel has no netem).
- Chaos faults appear as annotations on the environment and ETL dashboards, and in `envforge history`.
- `envforge chaos partition <nodes> [<other-nodes>]` and `envforge chaos stress <node> --cpu N --memory SIZE
  [--neighbor]`; stress runs inside the node's cgroup so it counts against the node's own limits (ADR-0035).
- Experiments as code (ADR-0036): `envforge experiment run|validate <file>` checks the steady state, injects
  faults, verifies a hypothesis (`always` / `eventually` PromQL checks), heals and measures the recovery;
  JSON report in `~/.envforge/experiments/`, summary in `history`, exit code 1 unless passed.
- `examples/etl-pipeline/experiments`: kafka-latency, processor-crash, warehouse-loss.
- Phase 4: remote hosts (ADR-0037). `envforge host add|list|check|remove` manages `~/.envforge/hosts.yaml`;
  hosts are reached with `ssh <target> docker system dial-stdio` (no agent), trying several ssh targets in
  order (e.g. Ethernet, then Wi-Fi). `host check` reports Docker, platform, memory, cgroup version and
  warnings; `doctor` checks that every host is reachable.
- `test/remote-host`: a Docker-in-Docker + sshd container standing in for a Raspberry Pi in tests.
- Node placement (ADR-0038): `host:` on a node (default `local`). Every command that loads a spec checks that
  the host is registered, that remote nodes declare `resources.memory`, and that nodes reached from another
  host publish their ports with the same number; `plan` and `up` check each remote host's memory budget
  (total minus reserve) and `plan` shows a per-host table.
- Multi-host environments (ADR-0039): `up`, `down`, `status`, `logs` and `exec` work across hosts. Each host
  gets its own network and keeps its nodes' volumes; images are pulled by the host that runs them; nodes on
  other hosts resolve to their host's address (`extra_hosts`), and nodes get `ENVFORGE_NODE_NAME`,
  `ENVFORGE_HOST` and `ENVFORGE_HOST_IP`. `hosts.yaml` accepts `localAddress:` and per-host `address:`.
- `status` shows a HOST column for multi-host environments; `list` counts remote nodes (`2/2 +2 remote`).
- Containers carry an `envforge.host` label.
- Builds on remote hosts (ADR-0040, supersedes ADR-0007): `build:` nodes placed on a remote host are built on
  that host over ssh, natively for its platform: a local context is streamed as a tar archive (honouring
  `.dockerignore`), a git repository is fetched by the host. Uses buildx when the host has it, otherwise the
  legacy `docker build`; `host check` reports which.
- Host agents (ADR-0041): `envforge host bootstrap|unbootstrap <host>` runs one Grafana Alloy per remote host
  (environment `agents-<host>`) with embedded cAdvisor and node_exporter; it scrapes the host's `metrics:`
  endpoints, ships logs, and pushes everything to the platform with a `host` label. `platform up` publishes
  Prometheus and Loki on the LAN when hosts are registered.
- Dashboard panels "Host temperature" and "Host CPU frequency"; alert `HostTemperatureHigh`.
- Chaos faults work on nodes of remote hosts; `stress` uses `--neighbor` automatically on cgroup v2 hosts;
  partitions across hosts are refused for now.
- Spec field `entrypoint` (overrides the image's entrypoint).
- Phase 5: blueprints (ADR-0042). `envforge init <blueprint> [dir] [--name env]` copies a runnable starter
  project (spec, code, README, experiments) and adapts it; `envforge blueprint list`. Blueprints are the
  embedded examples: etl-pipeline, microservices, web-app.
- `examples/web-app`: nginx + a standard-library Python app + Redis.
- `examples/microservices`: gateway, users and orders services, open-workload traffic, hand-written metrics,
  and the `users-latency` experiment.
- Snapshots (ADR-0043): `envforge snapshot save|restore|list|delete` copies an environment's named volumes on
  every host (Docker archive API, gzip, checksums) with a copy of the spec. A live save pauses the nodes
  (crash-consistent); a save after `down` is clean and much faster. Restore needs the environment down.
- Web UI (ADR-0044): `envforge ui [--port 4173] [--open]` serves a read-only single-page app on localhost:
  environment list, an interactive topology (start-wave columns, one lane per host, dependency arrows,
  live state, health and chaos faults), node details, live logs with a filter, alerts, faults, snapshots,
  history and Grafana links. JSON API with server-sent events. React + TypeScript + Vite in `web/`; the
  build is committed in `internal/ui/dist` and embedded, so building envforge needs no Node.js
  (`make ui` rebuilds it; CI checks it's up to date).
- Web UI actions (ADR-0045): up, down (optionally deleting volumes), restart, chaos faults from the node
  panel, heal, experiments from the spec's `experiments/` folder, and a spec editor validated as you type
  (save, or save and restart). Actions run envforge's own commands in-process as cancellable background
  jobs with live output; one at a time per environment. Every confirmation shows the equivalent command.
  Changing requests need an `X-Envforge` header (CSRF guard); `envforge ui --read-only` turns actions off.
- `spec.LoadData`: load a spec from content as if saved at a path (used to validate unsaved edits).
- Phase 6 (ADR-0046): GoReleaser builds for Windows, Linux and macOS (amd64, arm64) with checksums; a
  release workflow on `v*` tags that tests, takes the notes from CHANGELOG.md and creates a draft release;
  `make release-snapshot`; `scripts/release-notes.sh`.
- User guide (`docs/guide/`): install, first environment, spec reference, observability, chaos and
  experiments, hosts and Raspberry Pis, web UI, snapshots, troubleshooting. `docs/related-tools.md`
  compares envforge with Kurtosis, Testground, Compose, Pumba, Toxiproxy, Chaos Toolkit, Containerlab
  and others. README rewritten for users.
- `host check` warns when a host can't enforce memory limits (memory cgroup disabled, as on some Raspberry
  Pi OS kernels) and says how to enable it.
- `examples/etl-pipeline`: the processor survives losing its partitions during a commit (found with
  `chaos pause`) and counts it in `etl_commit_failures_total`.

### Changed
- The user catalog folder follows `ENVFORGE_HOME` (`<ENVFORGE_HOME>/catalog`), like every other envforge file.
- `envforge down` stops nodes gracefully (SIGTERM, then SIGKILL after the stop timeout) in reverse
  dependency order before removing them, so consumers can commit and leave their groups (ADR-0030).
  The rollback of a failed `up` still kills immediately.
- The `examples/etl-pipeline` processor uses a 10s Kafka session timeout.
- The environment name `platform` is reserved, and so are names starting with `agents-`.
- Host ports must be unique per host instead of per environment.
- Catalog kafka: the health check is a TCP check (`nc -z`); the Kafka CLI started a JVM every 3s, which
  throttled the broker in 20-30% of periods. Kafka is healthy in ~8s instead of ~17s.
- `status`, `list`, `logs` and `doctor` ignore helper containers (chaos faults): they are not nodes.
- Catalog exporters and the small platform agents (node-exporter, Alloy, Alertmanager) have more CPU
  headroom: 0.1 cores throttled their scrape bursts.
- `down` disconnects foreign containers (the platform's Alloy) from the environment network before removing it.
- On Windows, bind sources starting with `/` (paths in the Docker Desktop VM, e.g. `/var/run/docker.sock`)
  are no longer checked for existence on the local machine.
- `examples/build-demo` publishes the app built from GitHub on port 3001; 3000 is Grafana.
- The aspirational ETL spec moved from `examples/etl-pipeline` to `docs/vision/etl-pipeline.yaml`;
  `examples/` now contains only runnable specs.
