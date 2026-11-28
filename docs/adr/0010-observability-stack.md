# 0010. Observability stack

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

Metrics, centralized logs, alerts and history are required. Reusing existing tools is preferred.

## Decision

Prometheus, cAdvisor, node_exporter, exporters from the catalog, Loki, Grafana Alloy (log shipping; replaces the deprecated Promtail), Grafana and Alertmanager.

## Consequences

About 1 to 1.5 GB RAM on the local host. Pis run only the agents (cAdvisor, node_exporter, Alloy), with memory limits so they stay under about 150 MB.
