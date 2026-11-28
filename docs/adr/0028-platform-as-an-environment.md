# 0028. The monitoring platform is an envforge environment

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

[ADR-0010](0010-observability-stack.md) chose the tools and [ADR-0011](0011-long-lived-platform-stack.md) gave the platform its own lifecycle. This ADR fixes how the platform is defined, started and wired to the environments it monitors, on a single Docker host (multi-host agents come in Phase 4).

## Decision

- **Dogfooding**: the platform is an ordinary spec, [`platform/envforge.yaml`](../../platform/envforge.yaml), named `platform` and run by the same executor as user environments. It gets dependency ordering, health checks, rollback, named volumes, `status`, `list` and `doctor` for free. The name `platform` is reserved for it.
- **Embedded, then copied**: the spec and config files are embedded in the binary ([ADR-0018](0018-embed-assets-in-single-binary.md)). Every `envforge platform up` copies them to `<ENVFORGE_HOME>/platform/`, overwriting earlier copies and deleting files an older version installed, so Docker can bind-mount them. Runtime files (`prometheus/targets/`) are kept. Local edits are overwritten on purpose: the binary is the single source.
- **Docker host paths**: binds such as `/sys` or `/var/run` refer to the Docker host. On Windows that is the Docker Desktop VM, so `envforge` no longer checks that `/...` bind sources exist on Windows.
- **Labels instead of registration for container metrics**: one cAdvisor sees every container on the host. Prometheus copies the container labels `envforge.env` / `envforge.node` into `env` / `node` labels (`metric_relabel_configs`) and drops all other container labels to keep cardinality low. A new environment is therefore monitored without any registration step, and its history stays queryable after `down`.
- **No privileged containers**: cAdvisor and node_exporter run without `privileged`, host PID or devices, so the spec format needs no new fields. Consequences listed below.
- **Ports**: Grafana `127.0.0.1:3000`, Prometheus `127.0.0.1:9090`, bound to localhost only. Grafana allows anonymous viewing (read-only), and `admin`/`admin` is used for Explore and editing. Grafana 12 only supports the Viewer role for anonymous users.
- **Retention**: Prometheus keeps 15 days or 2 GB, in the `platform-prometheus-data` volume. `platform down` keeps the history, and `platform down --volumes` deletes it.
- **Dashboards**: provisioned from `platform/grafana/dashboards/*.json` with fixed uids, so `envforge up` can print a link (`/d/envforge-env?var-env=<env>`).

## Consequences

- The platform needs about 150 MB of RAM with the ETL example running (budget: 1.5 GB, N5).
- Without `/dev/kmsg`, cAdvisor reports no OOM events. The dashboard shows memory use against the limit instead, which warns before the kill happens.
- Docker Desktop's VM provides no per-container blkio statistics, so per-node disk I/O is missing there. Host disk I/O comes from node_exporter. Linux hosts (Phase 4) get per-node disk I/O from cAdvisor.
- node_exporter's network figures are those of its own network namespace, because it doesn't use host networking. Host network metrics come back with the Phase 4 host agents.
- cAdvisor reports the container creation time, so the dashboard shows the container's *age*, which a restart doesn't reset. Restart detection is left to the alerting step.
- Service-level metrics (exporters, application `/metrics`) need Prometheus to reach the environment network. That is the job of the `prometheus/targets/` file_sd folder, filled by `envforge up` in a later step.
