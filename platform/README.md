# Platform stack

Configuration of the long-lived services started by `envforge platform up`
(see [ADR-0011](../docs/adr/0011-long-lived-platform-stack.md)):

| Service | Purpose |
|---|---|
| Prometheus | Metrics storage and alert rules |
| Alertmanager | Alert routing (webhook to envforge) |
| Loki | Centralized logs |
| Grafana | Dashboards |
| registry | Local image registry for multi-arch images |

Per-host agents (`cAdvisor`, `node_exporter`, `Grafana Alloy`) are installed by `envforge host bootstrap`.
Configs are added in Phase 2.
