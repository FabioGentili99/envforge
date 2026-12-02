# Roadmap

| Phase | Goal | Scope | Status |
|---|---|---|---|
| **0: Spike** | Learn the Docker SDK | Read a minimal `envforge.yaml`, create a bridge network, start 2 containers that reach each other by name, tear down | ✅ Done |
| **1: MVP (single host)** | Usable for the ETL scenario | Spec model + JSON Schema + validation; `validate`, `plan`, `up`, `down`, `status`, `logs`, `exec`; build from public git repos; catalog v1 (postgres, kafka, redis, nginx); `dependsOn` + health checks; ports; labels; SQLite state; rollback; `doctor` | ✅ Done |
| **2: Observability** | See everything | `platform up/down`; Prometheus, cAdvisor, node_exporter, Loki, Alloy, Grafana; provisioned dashboards; catalog exporters; Alertmanager + default rules, alerts in the CLI | ✅ Done |
| **3: Chaos** | Test resilience | kill / pause / restart, latency, loss, partition, stress, heal; Grafana annotations; experiments as code | ✅ Done |
| **4: Multi-host (Raspberry Pi 3B)** | Real distribution | [ADR-0009](adr/0009-cross-host-networking.md) port-routed network driver; `host add/bootstrap`; SSH Docker clients; builds on the target host; placement + per-host budget validation | ✅ Done, real-Pi validation pending |
| **5: UX** | Comfort | Web UI (topology, status, YAML editor, Grafana links); blueprints (etl-pipeline, microservices, web-app); snapshots save/restore | ✅ Done |
| **6: Release** | Publish v1.0.0 | User guide, GoReleaser binaries (Windows, Linux, macOS; amd64 and arm64), demo GIF, tagged release | ⬜ In progress |

### Phase 1 progress

- [x] `dependsOn` with dependency-driven parallel start, health checks, cycle detection ([ADR-0021](adr/0021-readiness-and-dependency-scheduling.md))
- [x] `plan` (dependency waves), `--timeout`, parallel image pulls before anything is created
- [x] `ports` with per-host conflict detection; `status` shows health and ports
- [x] `logs` (multi-node, prefixed, `--follow`, `--tail`) and `exec` ([ADR-0020](adr/0020-exec-delegates-to-docker-cli.md))
- [x] `${VAR}` interpolation from `.env` ([ADR-0022](adr/0022-variable-interpolation.md)), named volumes + bind mounts, `down --volumes` ([ADR-0023](adr/0023-volume-lifecycle.md))
- [x] Catalog format + postgres, kafka, redis, nginx; `catalog list|show`; user templates in `~/.envforge/catalog` ([ADR-0024](adr/0024-catalog-template-format.md))
- [x] Build nodes from public git repos or local folders, `envforge build` ([ADR-0025](adr/0025-builds-via-docker-buildx.md))
- [x] JSON Schema for editors, `envforge schema`, drift tests ([ADR-0026](adr/0026-hand-written-json-schema.md))
- [x] SQLite state, `list`, `history`, `doctor [--fix]` ([ADR-0027](adr/0027-state-history-and-doctor.md))
- [x] Runnable ETL scenario: [examples/etl-pipeline](../examples/etl-pipeline/README.md)

### Phase 2 progress

- [x] `platform up/down/status`: the platform as an embedded envforge spec; cAdvisor, node_exporter, Prometheus, Grafana; `env`/`node` labels from container labels; environment overview dashboard; `up` prints the dashboard link ([ADR-0028](adr/0028-platform-as-an-environment.md))
- [x] Centralized logs: Loki + Alloy, `env`/`node` labels, logs row on the dashboard, `envforge logs` reads removed environments from Loki ([ADR-0029](adr/0029-centralized-logs.md))
- [x] Found through the logs: graceful `down` in reverse dependency order, failing node's last log lines in `up` errors ([ADR-0030](adr/0030-graceful-ordered-shutdown.md))
- [x] Service metrics: `metrics:` on nodes, discovered through labels and scraped by Alloy (remote write); `up`/`platform up` attach Alloy to environment networks; catalog exporters for postgres, kafka (consumer lag), redis; ETL example exposes its own metrics ([ADR-0031](adr/0031-service-metrics.md)). nginx exporter deferred (needs stub_status config)
- [x] Alerts: Alertmanager (no notifications, OQ1), 9 default rules with promtool unit tests, `envforge alerts`, ALERTS in `list`/`status`, alerts table on the dashboard ([ADR-0032](adr/0032-alerts.md))
- [x] Dashboards for PostgreSQL, Kafka (consumer lag per partition), Redis and the ETL pipeline, generated from `tools/grafana/dashboards.py` and linked to each other ([ADR-0033](adr/0033-generated-dashboards.md))

### Phase 3 progress

- [x] Faults as self-reverting helper containers; `chaos latency` (TCP proxy, works without netem), `loss`, `pause`, `kill`, `restart`, `list`, `heal`; annotations on the dashboards; chaos in `envforge history` ([ADR-0034](adr/0034-chaos-faults.md))
- [x] `chaos partition` (between groups of nodes, or one group against the rest) and `chaos stress` (CPU workers and memory inside the node's limits, or `--neighbor`) ([ADR-0035](adr/0035-partition-and-stress.md))
- [x] Experiments as code: steady state, faults, hypothesis (`always` / `eventually` checks), recovery time; `envforge experiment run|validate`; JSON reports and history; three ETL experiments ([ADR-0036](adr/0036-experiments-as-code.md))

### Phase 4 progress

No Pi is on the LAN yet: steps 1-5 are tested against [test/remote-host](../test/remote-host/README.md)
(Docker-in-Docker reached over SSH), step 6 on real hardware.

- [x] Remote hosts: `host add|list|check|remove`, `~/.envforge/hosts.yaml`, ssh transport (`docker system dial-stdio`), ordered fallback addresses (Ethernet/Wi-Fi), host facts and warnings, `doctor` checks hosts ([ADR-0037](adr/0037-remote-hosts.md))
- [x] Placement: `host:` on nodes, static checks (registered host, memory declared, per-host ports, same-number ports for cross-host dependencies), memory budget per host in `plan`/`up` ([ADR-0038](adr/0038-node-placement.md))
- [x] Multi-host `up/down/status/logs/exec`: a client per host routed by `envforge.host` labels, per-host networks and volumes, port-routed names via `extra_hosts`, `ENVFORGE_*` variables, `down --env` without the spec, remote `exec` over ssh ([ADR-0039](adr/0039-multi-host-environments.md))
- [x] Images for remote hosts: pulled by the host (multi-arch); `build:` nodes built natively on their host over ssh (context streamed as tar, git fetched by the host; buildx or legacy builder) ([ADR-0040](adr/0040-build-on-the-target-host.md), supersedes ADR-0007)
- [x] Host agents: `host bootstrap|unbootstrap`, one Alloy per host (embedded cAdvisor + node_exporter, service metrics, logs) pushing to the platform; temperature and CPU frequency panels, HostTemperatureHigh; chaos on remote nodes (`stress --neighbor` on cgroup v2) ([ADR-0041](adr/0041-host-agents.md))
- [ ] Validation on a real Raspberry Pi 3B (Wi-Fi and Ethernet)

### Phase 5 progress

- [x] Blueprints: `envforge init <blueprint>` and `blueprint list`; blueprints are the embedded runnable examples, adapted on copy; new examples web-app and microservices ([ADR-0042](adr/0042-blueprints.md))
- [x] Snapshots: `snapshot save|restore|list|delete`; volumes on every host via the Docker archive API, crash-consistent when live (nodes paused), clean after `down`; checksums ([ADR-0043](adr/0043-snapshots.md))
- [x] Web UI: `envforge ui`, an embedded single-page app on localhost: environment list; interactive topology by host with live state, health and faults; live logs; alerts, faults, snapshots, history; Grafana links ([ADR-0044](adr/0044-web-ui.md))
- [x] Web UI actions: up/down/restart, chaos and heal, experiments, spec editor with live validation; envforge's own commands run as cancellable jobs; CSRF guard ([ADR-0045](adr/0045-ui-actions.md))

### Phase 6 progress

- [x] Release builds with GoReleaser: Windows, Linux, macOS on amd64 and arm64, checksums, reproducible, version stamped ([ADR-0046](adr/0046-release-process.md))
- [x] Release workflow on `v*` tags: tests, notes from CHANGELOG.md, draft GitHub release
- [x] User guide ([docs/guide](guide/README.md)) and README for users; [related tools](related-tools.md)
- [x] Screenshots in the README and the guide (web UI, Grafana); CHANGELOG section for 1.0.0
- [ ] Repository published on GitHub; tag `v1.0.0`, review the draft release, publish

## Ideas (unscheduled)

- Load generator integration (k6)
- Traffic matrix view between nodes
- Multi-step experiments (fault A, then B) and a JSON Schema for experiment files
- `envforge init` to scaffold an `envforge.yaml`; submit the schema to SchemaStore after publishing
- VM provider (for different kernels)

## Open questions

| # | Question | Needed by |
|---|---|---|

## Resolved questions

| Question | Answer | Recorded in |
|---|---|---|
| Implementation language | Go | [ADR-0004](adr/0004-go-as-implementation-language.md) |
| Raspberry Pi hardware | Pi 3B, 1 GB RAM | [ADR-0016](adr/0016-raspberry-pi-3b-constraints.md) |
| Docker on the Windows host | Docker Desktop | [ADR-0009](adr/0009-cross-host-networking.md) |
| Cross-host networking | Port-routed (non-flat): per-host bridges + same-number published ports + generated `extra_hosts` | [ADR-0009](adr/0009-cross-host-networking.md) |
| Private git repos | Not needed (public repos only) | [architecture F7](architecture.md) |
| OQ3: Pis wired or Wi-Fi | Wi-Fi now, Ethernet possible: hosts list several ssh addresses, tried in order | [ADR-0037](adr/0037-remote-hosts.md) |
| OQ2: web UI stack | A single-page app (richer interactions, e.g. an interactive topology), embedded in the binary | [ADR-0044](adr/0044-web-ui.md) |
| OQ1: alert notification channel | None: alerts are shown by the CLI and Grafana; a receiver can be added to the Alertmanager config | [ADR-0032](adr/0032-alerts.md) |
| Project name and license | envforge, MIT | [ADR-0017](adr/0017-project-name-license-and-layout.md) |
