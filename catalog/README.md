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

| Service | Default version | Notes |
|---|---|---|
| [kafka](kafka/template.yaml) | 4.1.0 | KRaft single node. Internal `<node>:9092`, host `localhost:29092` |
| [postgres](postgres/template.yaml) | 17 | Mount `./init` on `/docker-entrypoint-initdb.d` for a schema |
| [redis](redis/template.yaml) | 7.4 | Append-only persistence, `maxmemory` param |
| [nginx](nginx/template.yaml) | 1.27 | Bind-mount your config or static site |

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
```

Variables available in `node`: `${version}`, `${node}` and every `${<param>}`.

## Rules for contributions

- Images must be multi-arch (`linux/amd64` + `linux/arm64`) so they run on Raspberry Pi hosts.
- Define a `healthcheck`: dependents wait for it.
- Declare `minMemory` honestly (ADR-0016: a Pi 3B has ~700 MB for nodes).
- Use named volumes only (`${node}-<something>`), no bind mounts, no `ports`, no `dependsOn`.
- `go test ./internal/catalog/` checks that every template expands to a valid spec.

Your own templates go in `~/.envforge/catalog/<name>/template.yaml`. They can add services or replace built-in ones.
