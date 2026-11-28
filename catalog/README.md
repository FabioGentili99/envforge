# Service catalog

Ready-made services that a node can use with `service: <name>` in `envforge.yaml`.
Each service is a folder:

```
catalog/<service>/
  template.yaml    # image per version, default resources, minMemory, ports, env, params schema
  healthcheck      # how envforge decides the service is ready
  exporter.yaml    # optional: metrics exporter sidecar
  dashboard.json   # optional: Grafana dashboard provisioned automatically
```

Rules:

- Images must be multi-arch (`linux/amd64` + `linux/arm64`).
- Every template declares `minMemory`, so the validator can warn about placements on small hosts (Raspberry Pi 3B).

Planned for v1: `postgres`, `kafka` (KRaft), `redis`, `nginx`. Later: `clickhouse`, `minio`, `rabbitmq`.
The template format will be finalized in Phase 1.
