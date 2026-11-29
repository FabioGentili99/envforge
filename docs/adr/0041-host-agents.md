# 0041. Host agents: one Alloy per remote host, pushing to the platform

- **Status**: Accepted
- **Date**: 2026-11-29

## Context

The platform ([ADR-0028](0028-platform-as-an-environment.md)–[ADR-0032](0032-alerts.md)) monitors the containers of the machine running envforge. Nodes on remote hosts ([ADR-0039](0039-multi-host-environments.md)) need the same container metrics, service metrics, logs and alerts, plus what matters on a Raspberry Pi: its temperature and throttling. [ADR-0010](0010-observability-stack.md) planned cAdvisor, node_exporter and Alloy on each Pi under about 150 MB, and [ADR-0016](0016-raspberry-pi-3b-constraints.md) reserves 300 MB per Pi for the OS and agents. Chaos faults ([ADR-0034](0034-chaos-faults.md)) also have to work on remote nodes.

## Decision

- **One container per host**: Grafana Alloy alone, using its embedded exporters, `prometheus.exporter.cadvisor` (container metrics) and `prometheus.exporter.unix` (host metrics, including `node_thermal_zone_temp` and CPU frequency). The same Alloy discovers the host's envforge containers to scrape `metrics:` endpoints and ship logs. One process instead of three keeps it near the budget: it uses about 70 MB with a 160 MB limit.
- **Push, not pull**: the agent remote-writes metrics to the platform's Prometheus and pushes logs to its Loki, using the address the host reaches this machine at (`localAddress`, [ADR-0039](0039-multi-host-environments.md)). Its series carry `host=<name>`, and container series get the same `env`/`node` labels as the platform's own cAdvisor job, so the existing dashboards, logs panels and alert rules cover remote nodes unchanged.
- **The agent is an envforge environment**, `agents-<host>`, with one node placed on the host. It reuses multi-host `up`/`down`/`status`/`logs`. The prefix `agents-` is reserved. `envforge host bootstrap <host>` (re)deploys it, and `envforge host unbootstrap <host>` removes it. Its configuration is generated from [`platform/agent/config.alloy`](../../platform/agent/config.alloy) and travels in an environment variable that the container writes to a file at start (new spec field `entrypoint`), so nothing is copied to the host.
- **Scraping nodes**: like the platform's Alloy ([ADR-0031](0031-service-metrics.md)), the agent joins the environment networks on its host. `up` attaches it to new environments, and `bootstrap` attaches it to existing ones.
- **The platform accepts pushes from the LAN**: when hosts are registered, `platform up` publishes Prometheus (9090) and Loki (3100) on all interfaces, and says so. Grafana stays on localhost. `bootstrap` warns if the platform runs, but was started bound to localhost only.
- **Dashboards and alerts**: "Host temperature" and "Host CPU frequency" panels, and a `HostTemperatureHigh` rule (above 75 °C for 5m; Pis throttle from about 80 °C), with a promtool test.
- **Chaos on remote nodes**: `chaos` connects to the environment's hosts and runs each helper next to its target, on the target's daemon. `stress` falls back to `--neighbor` on cgroup v2 hosts (Raspberry Pi OS Bookworm). Partitions between nodes of different hosts are refused: a remote node is reached at its host's IP, so blocking it precisely needs port-level rules (future work).

## Consequences

- Tested with the stand-in host: host and container metrics from the stand-in, the remote node's `/metrics` scraped by its agent, its logs in Loki (`envforge logs --history` included), pause, stress, kill and heal on the remote node, and the cross-host partition refused.
- On a home LAN, anyone on the network can push metrics and logs to the platform while it runs. That's acceptable for a lab, and documented. TLS and authentication are future work.
- The platform must be (re)started after the first host is added, so that it binds to the LAN.
- Pi throttling flags (`vcgencmd get_throttled`) aren't collected: the agent sees temperature and frequency, from which throttling can be inferred.
- A fault's end time is computed after its helper image is pulled, because the first pull on a small host can take a minute. This was found while testing on the stand-in.
