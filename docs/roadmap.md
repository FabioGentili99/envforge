# Roadmap

| Phase | Goal | Scope | Status |
|---|---|---|---|
| **0: Spike** | Learn the Docker SDK | Read a minimal `envforge.yaml`, create a bridge network, start 2 containers that reach each other by name, tear down | ✅ Done |
| **1: MVP (single host)** | Usable for the ETL scenario | Spec model + JSON Schema + validation; `validate`, `plan`, `up`, `down`, `status`, `logs`, `exec`; build from public git repos; catalog v1 (postgres, kafka, redis, nginx); `depends_on` + health checks; ports; labels; SQLite state; rollback; `doctor` | ⬜ Next |
| **2: Observability** | See everything | `platform up/down`; Prometheus, cAdvisor, node_exporter, Loki, Alloy, Grafana; provisioned dashboards; catalog exporters; Alertmanager + default rules + webhook into CLI | ⬜ |
| **3: Chaos** | Test resilience | kill / pause / restart, latency, loss, partition, stress, heal; Grafana annotations | ⬜ |
| **4: Multi-host (Raspberry Pi 3B)** | Real distribution | [ADR-0009](adr/0009-cross-host-networking.md) port-routed network driver; `host add/bootstrap`; SSH Docker clients; buildx multi-arch; local registry; placement + per-host budget validation | ⬜ |
| **5: UX** | Comfort | Web UI (topology, status, YAML editor, Grafana links); blueprints (etl-pipeline, microservices, web-app); snapshots save/restore | ⬜ |
| **6: Release** | Publish v1.0.0 | User guide, GoReleaser binaries (windows/amd64, linux/amd64, linux/arm64), demo GIF, tagged release | ⬜ |

## Ideas (unscheduled)

- Load generator integration (k6)
- Traffic matrix view between nodes
- Test scenarios as code: `up` → run test → collect report → `down`
- VM provider (for different kernels)

## Open questions

| # | Question | Needed by |
|---|---|---|
| OQ1 | Alert notification channel beyond CLI/UI (Telegram, email, desktop toast)? | Phase 2 |
| OQ2 | Web UI stack: server-rendered HTML + htmx (simple, Go-friendly) or a SPA? | Phase 5 |
| OQ3 | Are the Pis wired (Ethernet) or on Wi-Fi? | Phase 4 |

## Resolved questions

| Question | Answer | Recorded in |
|---|---|---|
| Implementation language | Go | [ADR-0004](adr/0004-go-as-implementation-language.md) |
| Raspberry Pi hardware | Pi 3B, 1 GB RAM | [ADR-0016](adr/0016-raspberry-pi-3b-constraints.md) |
| Docker on the Windows host | Docker Desktop | [ADR-0009](adr/0009-cross-host-networking.md) |
| Cross-host networking | Port-routed (non-flat): per-host bridges + same-number published ports + generated `extra_hosts` | [ADR-0009](adr/0009-cross-host-networking.md) |
| Private git repos | Not needed (public repos only) | [architecture F7](architecture.md) |
| Project name and license | envforge, MIT | [ADR-0017](adr/0017-project-name-license-and-layout.md) |
