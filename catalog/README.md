# Service catalog

Ready-made services that a node can use with `service: <name>`:

```yaml
nodes:
  - name: warehouse
    service: postgres
    version: "17"                       # optional, default from the template
    params:                             # optional, see `envforge catalog show postgres`
      database: analytics
      password: ${PG_PASSWORD}
    ports: ["15432:5432"]               # any normal node field overrides the template
```

| Service | Default version | Exporter | Notes |
|---|---|---|---|
| [kafka](kafka/template.yaml) | 4.1.0 | kafka-exporter (topics, offsets, consumer lag) | KRaft single node. Internal `<node>:9092`, host `localhost:29092` |
| [postgres](postgres/template.yaml) | 17 | postgres_exporter | Mount `./init` on `/docker-entrypoint-initdb.d` for a schema |
| [redis](redis/template.yaml) | 7.4 | redis_exporter | Append-only persistence, `maxmemory` param |
| [nginx](nginx/template.yaml) | 1.27 | - | Bind-mount your config or static site |

A service with an exporter also adds a node `<node>-exporter`, scraped by the platform
([ADR-0031](../docs/adr/0031-service-metrics.md)). Skip it with `params: {exporter: "false"}`.

Run `envforge catalog list` and `envforge catalog show <service>` for parameters, docs and the exact node a service expands to.

## Template format

Each service is a folder with a `template.yaml` (see [ADR-0024](../docs/adr/0024-catalog-template-format.md)):

```yaml
name: redis                  # must match the folder name
description: One-line description shown by `catalog list`.
defaultVersion: "7.4"
minMemory: 32Mi              # specs with a lower memory limit are rejected
docs: |
  Free text shown by `catalog show`: how to connect, what to mount, etc.
params:
  maxmemory:
    default: 128mb
    description: What it does.
    # required: true         # no default; the user must set it
node:                        # a regular spec node fragment
  image: redis:${version}-alpine
  command: [redis-server, --maxmemory, "${maxmemory}"]
  volumes:
    - ${node}-data:/data     # ${node} is the node's name: volumes are per node
  healthcheck:
    cmd: redis-cli ping | grep -q PONG
  resources: { cpus: 0.5, memory: 256Mi }
exporter:                    # optional: a Prometheus exporter, added as node "<node>-exporter"
  image: oliver006/redis_exporter:v1.74.0
  env:
    REDIS_ADDR: redis://${node}:6379
  metrics: { port: 9121 }    # required for an exporter
  resources: { cpus: 0.25, memory: 32Mi }
```

Variables available in `node` and `exporter`: `${version}`, `${node}` and every `${<param>}`.
A template with an exporter automatically gets the `exporter` param (`"true"` by default).

## Rules for contributions

- Images must be multi-arch (`linux/amd64` + `linux/arm64`) so they run on Raspberry Pi hosts.
- Define a `healthcheck`: dependents wait for it. Keep it cheap: it runs every few seconds for the node's
  whole life (a check that starts a JVM throttled Kafka, see ADR-0035).
- Declare `minMemory` honestly (ADR-0016: a Pi 3B has ~700 MB for nodes).
- Use named volumes only (`${node}-<something>`), no bind mounts, no `ports`, no `dependsOn`.
- `go test ./internal/catalog/` checks that every template expands to a valid spec.

Your own templates go in `~/.envforge/catalog/<name>/template.yaml`. They can add services or replace built-in ones.
