# Platform stack

The long-lived monitoring services started by `envforge platform up`
([ADR-0011](../docs/adr/0011-long-lived-platform-stack.md), [ADR-0028](../docs/adr/0028-platform-as-an-environment.md)).
The platform is an envforge environment itself, defined in [envforge.yaml](envforge.yaml).

These files are embedded in the binary and copied to `~/.envforge/platform/` on every
`platform up` (edits there are overwritten).

| Service | Purpose | URL |
|---|---|---|
| cAdvisor | CPU, memory, network, disk I/O of every container, labelled `env` / `node` | - |
| node_exporter | Host metrics (on Docker Desktop: the Docker VM) | - |
| Prometheus | Metrics storage (15 days / 2 GB) | http://localhost:9090 |
| Grafana | Dashboards, provisioned from [grafana/dashboards](grafana/dashboards) | http://localhost:3000 |

Coming in the next Phase 2 steps: Loki + Alloy (logs), service metrics via
[prometheus/targets](prometheus/targets), Alertmanager and alert rules.
The local image registry comes with multi-host support (Phase 4).

| Path | Content |
|---|---|
| [prometheus/prometheus.yml](prometheus/prometheus.yml) | Scrape jobs, `env`/`node` relabelling |
| [grafana/provisioning](grafana/provisioning) | Datasource and dashboard provider |
| [grafana/dashboards](grafana/dashboards) | Dashboard JSON (fixed uids, linked from `envforge up`) |
