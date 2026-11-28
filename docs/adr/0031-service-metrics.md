# 0031. Service metrics: labels, exporters and Alloy as the scraper

- **Status**: Accepted
- **Date**: 2026-11-28
- **Amends**: [ADR-0028](0028-platform-as-an-environment.md) (drops the planned file_sd folder)

## Context

Container metrics come from cAdvisor ([ADR-0028](0028-platform-as-an-environment.md)). Service-level metrics are required too (F12): database connections, Kafka consumer lag, and the application's own counters. They come from HTTP `/metrics` endpoints inside the environment networks, which the platform can't reach by default.

## Decision

- **Spec**: a node declares its endpoint with `metrics: {port, path}` (path defaults to `/metrics`). The port is a container port, not a published one.
- **Labels, not files**: the executor writes `envforge.metrics.port` and `envforge.metrics.path` container labels. ADR-0028 planned `file_sd` target files written by `up`. Labels make them unnecessary: discovery reads live containers, so there's nothing to write, clean up or get out of sync. This is consistent with [ADR-0013](0013-state-in-sqlite-with-labels-as-truth.md).
- **Alloy scrapes, Prometheus stores**: the platform's Alloy already watches the Docker socket. It keeps containers with a metrics label, scrapes them every 10s and pushes the samples to Prometheus with remote write (`--web.enable-remote-write-receiver`). Prometheus runs as an unprivileged user and can't read the socket. It is also the Phase 4 shape: one Alloy per host scrapes local services and pushes to the central Prometheus.
- **Labels on the series**: `env`, `node`, `job="services"`, and `instance="<env>/<node>"` (stable across `up`s, unlike the container IP).
- **Reaching the networks**: `envforge up` connects `platform-alloy` to the environment network when the platform runs. `envforge platform up` connects it to every existing environment network, because a fresh Alloy container has none. Running it again repairs missing connections. `network.Remove` disconnects foreign containers first, because Docker refuses to remove a network with active endpoints.
- **Catalog exporters**: a template can declare `exporter:`, a node fragment with an image and `metrics`, using the same variables as the service. Expansion adds it as `<node>-exporter`, right after the service, depending on it. Every such template gets a `exporter` param (default `"true"`), and `params: {exporter: "false"}` skips it. Built in: postgres (postgres_exporter), kafka (kafka-exporter, protocol 3.9 against Kafka 4), redis (redis_exporter).

## Consequences

- Any node becomes observable with two lines of YAML, and catalog services are observable with none.
- An exporter is a visible node: `plan`, `status` and `list` show it, it counts towards the node total, and it costs about 10 MB of RAM. This follows one node, one container ([ADR-0014](0014-one-node-one-container.md)).
- nginx has no exporter yet: it needs a `stub_status` endpoint in its configuration, and templates can't ship configuration files.
- If the platform starts after an environment, that environment's endpoints are scraped once `platform up` attaches Alloy.
- Scrape health is visible as `up{job="services"}`, both in the dashboard's "Scrape targets" table and for alert rules (next step).
