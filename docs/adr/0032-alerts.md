# 0032. Alerts: Prometheus rules, Alertmanager without notifications

- **Status**: Accepted
- **Date**: 2026-11-28
- **Resolves**: OQ1 (alert notification channel)

## Context

Alerts are required (F14). [ADR-0010](0010-observability-stack.md) picked Prometheus rules and Alertmanager. Open question OQ1 asked where alerts should go. For a learning tool on one machine, the user chose the CLI and Grafana only, with no external channel.

## Decision

- **Rules** live in [`platform/prometheus/rules/envforge.rules.yml`](../../platform/prometheus/rules/envforge.rules.yml). They are evaluated every 10s, carry `env`/`node` where they apply, and have a `severity` of `critical`, `warning` or `info`:

  | Alert | Fires when |
  |---|---|
  | NodeDown | a node was seen in the last hour but not in the last 30s, while its environment still has running containers |
  | MemoryNearLimit | working set above 90% of the memory limit for 2m |
  | CPUThrottled | throttled in more than 25% of periods **and** losing more than 50 ms per second, for 5m |
  | ScrapeTargetDown | a `metrics:` endpoint of a running node fails for 1m |
  | PostgresDown, RedisDown | the exporter can't reach its service for 1m |
  | KafkaConsumerLagGrowing | a consumer group's lag is above 500 and still growing, for 2m |
  | HostMemoryHigh, HostDiskAlmostFull | Docker host memory above 90%, or a writable local filesystem below 10% free, for 5m |

- **NodeDown without knowing the spec**: cAdvisor stops reporting a container once it is gone, so the rule looks back an hour (`max_over_time`) and aggregates by `env, node`. Aggregating means a node recreated as a new container doesn't fire. Requiring other running containers of the same environment means a normal `envforge down`, where everything goes together, doesn't fire either.
- **Tested rules**: [`envforge.rules.test.yml`](../../platform/prometheus/rules/envforge.rules.test.yml) holds `promtool` unit tests, including the cases that must *not* fire. They run with `make test-rules` and in CI. Prometheus loads only `*.rules.yml`.
- **Alertmanager** (`127.0.0.1:9093`) groups by `env, alertname` and inhibits ScrapeTargetDown while NodeDown fires for the same node. Its only receiver is a no-op named `cli`: nothing is sent. Silences are kept in a volume.
- **Where alerts show up**: `envforge alerts [--env] [-v]` reads the Alertmanager API, including suppressed alerts, which are marked. `envforge list` gets an ALERTS column and `envforge status` a footer, but only when the platform runs. The dashboard has an Alerts table (`ALERTS{env="$env"}`, pending and firing), and Grafana has an Alertmanager datasource for its Alerting UI.

## Consequences

- No credentials or network access are needed, and nothing pings the user at night. Adding a receiver (Telegram, email, webhook) is a change to `platform/alertmanager/alertmanager.yml` only.
- Testing the rules against a live system surfaced noise that the first draft would have shipped. Exporters with a 0.1 CPU limit were throttled in about 50% of periods while losing only about 40 ms per second. Docker Desktop mounts the Windows drive over 9p, and that mount looked like a nearly full host disk. The rules now require real lost time and skip 9p, `drvfs` and read-only filesystems. Exporters and the small platform agents also got more CPU headroom (limits, not reservations).
- A stopped container leaves Alloy's discovery, so ScrapeTargetDown covers a *running* node whose endpoint fails (wrong port, hung process), and NodeDown covers a stopped one. The inhibit rule matters only when both happen at once.
- There is no restart or OOM alert: cAdvisor on Docker Desktop reports neither (see [ADR-0028](0028-platform-as-an-environment.md)).
- NodeDown resolves an hour after the node disappeared, or as soon as it runs again.
