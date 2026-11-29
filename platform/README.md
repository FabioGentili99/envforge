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
| Loki | Log storage (15 days), read by Grafana and `envforge logs` | http://localhost:3100 (API) |
| Alloy | Ships the logs of every envforge container to Loki, and scrapes nodes with `metrics:` into Prometheus | - |
| Alertmanager | Groups and inhibits alerts from the [rules](prometheus/rules); sends nothing, read by `envforge alerts` | http://localhost:9093 |
| Grafana | Dashboards, provisioned from [grafana/dashboards](grafana/dashboards) | http://localhost:3000 |

Remote hosts run an agent (`envforge host bootstrap <host>`, [ADR-0041](../docs/adr/0041-host-agents.md)): one Alloy
from [agent/config.alloy](agent/config.alloy) that pushes container and host metrics, service metrics and logs here.
When hosts are registered, `platform up` publishes Prometheus and Loki on the LAN so agents can push; Grafana
stays on localhost.

| Path | Content |
|---|---|
| [prometheus/prometheus.yml](prometheus/prometheus.yml) | Scrape jobs, `env`/`node` relabelling |
| [prometheus/rules](prometheus/rules) | Alert rules and their promtool unit tests (`make test-rules`) |
| [alertmanager/alertmanager.yml](alertmanager/alertmanager.yml) | Routing (no receivers), inhibition |
| [loki/loki.yaml](loki/loki.yaml) | Single-process Loki, filesystem storage, retention |
| [alloy/config.alloy](alloy/config.alloy) | Container discovery, log labels, service metrics scraping (remote write) |
| [grafana/provisioning](grafana/provisioning) | Datasources (Prometheus, Loki, Alertmanager) and dashboard provider |
| [grafana/dashboards](grafana/dashboards) | Dashboards: environment overview, PostgreSQL, Kafka, Redis, ETL pipeline. **Generated** by [tools/grafana/dashboards.py](../tools/grafana/dashboards.py) (`make dashboards`) |
