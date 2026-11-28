# 0029. Centralized logs with Loki and Alloy

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

Centralized logs are required (F13), and so is history after teardown (F14). [ADR-0010](0010-observability-stack.md) picked Loki and Grafana Alloy. This ADR fixes how logs are collected and labelled, and how the CLI reads them.

## Decision

- **Collection through the Docker API**: one Alloy per host uses `discovery.docker` (filter `envforge.managed=true`) and `loki.source.docker` on the Docker socket. This works the same on Docker Desktop and Linux, needs no access to Docker's log files, and doesn't change the containers' logging driver. `docker logs` and `envforge logs` keep working.
- **Labels**: `env`, `node`, `stream` (stdout/stderr) and `host`, plus `service_name = <env>/<node>` for Grafana's Logs Drilldown. Nothing else becomes a label, because every label combination is a separate Loki stream. Loki 3 adds `detected_level` as structured metadata, and the dashboard filters error lines with it.
- **Storage**: a single Loki process with the filesystem backend and the TSDB index (schema v13). 15-day retention is enforced by the compactor, the same as for metrics. Data lives in the `platform-loki-data` volume. Alloy keeps its read positions in `platform-alloy-data`, so a restart neither loses nor repeats lines.
- **Grafana**: a provisioned Loki datasource and a logs row on the environment dashboard: log lines and error lines per node, plus a logs panel. A "Search logs" text box applies a case-insensitive regex.
- **`envforge logs`** reads from Docker as before. For an environment that is not running, it falls back to Loki at `127.0.0.1:3100` when the platform is up. `--history` forces Loki, for example to see lines from before a node was recreated. `--since` bounds the lookback (default 24h), and `--tail` limits the lines, up to Loki's 5000 per query. History lines carry a timestamp because they can span days. `--follow` stays Docker-only.

## Consequences

- Logs of removed environments stay available for 15 days, from the CLI and from Grafana.
- A container that lives less than one discovery interval (2s) can be missed: Alloy never sees it. The most common case is a node crashing during `up`, and it is covered separately: the executor puts the node's last log lines into the error before the rollback removes it ([ADR-0030](0030-graceful-ordered-shutdown.md)).
- Alloy logs a harmless "No such container" error when a container is removed between discovery and inspection.
- Loki and Alloy add about 190 MB of RAM. The whole platform uses about 370 MB with the ETL example running.
- The Alloy image has no HTTP client, so it has no health check: it is ready once it runs.
