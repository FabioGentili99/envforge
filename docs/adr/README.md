# Architecture Decision Records

Every significant design decision is recorded here. To add one, copy [`0000-template.md`](0000-template.md) to the next number.
ADRs are never deleted. Superseded ones are marked as such.

| # | Decision | Status |
|---|---|---|
| [0001](0001-record-architecture-decisions.md) | Record architecture decisions | Accepted |
| [0002](0002-containers-as-nodes.md) | Nodes are Docker containers | Accepted |
| [0003](0003-no-kubernetes.md) | Do not build on Kubernetes | Accepted |
| [0004](0004-go-as-implementation-language.md) | Go as the implementation language | Accepted |
| [0005](0005-yaml-as-source-of-truth.md) | YAML spec as source of truth, CLI + Web UI on top | Accepted |
| [0006](0006-immutable-environments.md) | Immutable environments | Accepted |
| [0007](0007-multi-arch-images-and-local-registry.md) | Multi-arch images and a local registry | Superseded by 0040 |
| [0008](0008-docker-over-ssh-for-remote-hosts.md) | Remote hosts via the Docker API over SSH | Accepted |
| [0009](0009-cross-host-networking.md) | Cross-host networking | Accepted (port-routed) |
| [0010](0010-observability-stack.md) | Observability stack | Accepted |
| [0011](0011-long-lived-platform-stack.md) | Long-lived platform stack | Accepted |
| [0012](0012-chaos-via-sidecar-containers.md) | Failure injection through sidecars | Accepted |
| [0013](0013-state-in-sqlite-with-labels-as-truth.md) | SQLite state, labels as ground truth | Accepted |
| [0014](0014-one-node-one-container.md) | One node = one container | Accepted |
| [0015](0015-multi-host-designed-in-implemented-later.md) | Multi-host designed in, implemented later | Accepted |
| [0016](0016-raspberry-pi-3b-constraints.md) | Raspberry Pi 3B constraints | Accepted |
| [0017](0017-project-name-license-and-layout.md) | Name, license and repository layout | Accepted |
| [0018](0018-embed-assets-in-single-binary.md) | Embed assets in a single binary | Accepted |
| [0019](0019-camelcase-spec-fields.md) | camelCase field names in envforge.yaml | Accepted |
| [0020](0020-exec-delegates-to-docker-cli.md) | `exec` delegates to the docker CLI | Accepted |
| [0021](0021-readiness-and-dependency-scheduling.md) | Readiness semantics and dependency scheduling | Accepted |
| [0022](0022-variable-interpolation.md) | Variable interpolation in envforge.yaml | Accepted |
| [0023](0023-volume-lifecycle.md) | Volume lifecycle | Accepted |
| [0024](0024-catalog-template-format.md) | Catalog template format and merge rules | Accepted |
| [0025](0025-builds-via-docker-buildx.md) | Build node images with `docker buildx` | Accepted |
| [0026](0026-hand-written-json-schema.md) | Hand-written JSON Schema, kept in sync by tests | Accepted |
| [0027](0027-state-history-and-doctor.md) | State database, history and `envforge doctor` | Accepted |
| [0028](0028-platform-as-an-environment.md) | The monitoring platform is an envforge environment | Accepted |
| [0029](0029-centralized-logs.md) | Centralized logs with Loki and Alloy | Accepted |
| [0030](0030-graceful-ordered-shutdown.md) | Graceful shutdown in reverse dependency order | Accepted |
| [0031](0031-service-metrics.md) | Service metrics: labels, exporters and Alloy as the scraper | Accepted |
| [0032](0032-alerts.md) | Alerts: Prometheus rules, Alertmanager without notifications | Accepted |
| [0033](0033-generated-dashboards.md) | Grafana dashboards are generated from Python | Accepted |
| [0034](0034-chaos-faults.md) | Chaos faults: self-reverting helpers, latency without netem | Accepted |
| [0035](0035-partition-and-stress.md) | Partitions and stress inside a node's limits | Accepted |
| [0036](0036-experiments-as-code.md) | Chaos experiments as code | Accepted |
| [0037](0037-remote-hosts.md) | Remote hosts: registry, SSH transport, fallback addresses | Accepted |
| [0038](0038-node-placement.md) | Node placement: `host:`, memory budgets and cross-host port rules | Accepted |
| [0039](0039-multi-host-environments.md) | Multi-host environments: per-host clients, labels and port-routed names | Accepted |
| [0040](0040-build-on-the-target-host.md) | Build images on the host that runs them | Accepted |
| [0041](0041-host-agents.md) | Host agents: one Alloy per remote host, pushing to the platform | Accepted |
| [0042](0042-blueprints.md) | Blueprints are the runnable examples | Accepted |
| [0043](0043-snapshots.md) | Snapshots: volumes copied through the Docker archive API | Accepted |
| [0044](0044-web-ui.md) | Web UI: an embedded single-page app, read-only first | Accepted |
| [0045](0045-ui-actions.md) | Web UI actions: envforge's own commands, run as jobs | Accepted |
| [0046](0046-release-process.md) | Releases: GoReleaser on a tag, draft first | Accepted |
