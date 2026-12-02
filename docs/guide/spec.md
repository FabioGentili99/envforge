# The spec: `envforge.yaml`

An environment is one YAML file. Unknown fields are errors, so typos are caught. `envforge validate` reports every problem at once, and `envforge schema` gives your editor completion (see [Install](install.md#editor-support)).

```yaml
apiVersion: envforge/v1
name: etl                       # environment name: lowercase letters, digits, dashes
nodes:
  - name: kafka                 # the node's DNS name for the other nodes
    service: kafka              # from the catalog: image, health check, volume, exporter
    ports: ["29092"]
  - name: processor
    build: { path: ./processor }
    dependsOn: [kafka, warehouse]
    env: { BROKERS: "kafka:9092" }
    resources: { cpus: 0.5, memory: 128Mi }
    metrics: { port: 8000 }
  - name: warehouse
    service: postgres
    params: { user: etl, password: "${PG_PASSWORD:-etl}", database: analytics }
    volumes: ["./init:/docker-entrypoint-initdb.d:ro"]
```

## Where a node's software comes from

Each node uses exactly one of these:

| Field | Use |
|-------|-----|
| `image: nginx:1.27-alpine` | Any image from a registry, pulled if missing. |
| `service: postgres` | A [catalog](#the-catalog) service, configured with `params` (and optionally `version`). |
| `build:` | An image built from your code (see [below](#build-from-code)). |

## Node fields

| Field | Example | Meaning |
|-------|---------|---------|
| `name` | `orders` | Unique in the environment. Other nodes reach it as `orders` (DNS), on any host. |
| `command` | `[python, -u, app.py]` | Replaces the image's default command. |
| `entrypoint` | `[sh, -c]` | Replaces the image's entrypoint. Useful when the entrypoint is the program itself (`command` then becomes its arguments). |
| `env` | `{ LOG_LEVEL: debug }` | Environment variables. |
| `resources` | `{ cpus: 0.5, memory: 256Mi }` | Limits. `cpus` is a share of the host's CPUs. `memory` takes `Mi`, `Gi` or `M` units. Set them: they make experiments realistic and let envforge check that a host has room. |
| `dependsOn` | `[kafka, warehouse]` | Start this node only once these are **ready**. A cycle is an error that names its path. |
| `healthcheck` | see below | When the node counts as ready. |
| `ports` | `["8080", "8081:80", "127.0.0.1:5432:5432", "5353/udp"]` | Publish container ports on the host: `host:container`. A bare number publishes it on the same number. Two nodes can't publish the same host port on one host. |
| `volumes` | `["pgdata:/var/lib/postgresql/data", "./conf:/etc/app:ro"]` | A **named volume** (`pgdata`) belongs to the environment (Docker name `<env>-pgdata`) and survives `down`. A **path** (`./conf`, relative to the spec) is mounted from your disk and must exist. |
| `metrics` | `{ port: 8000, path: /metrics }` | The node serves Prometheus metrics. With the platform running, they are collected automatically ([Observability](observability.md#your-own-metrics)). |
| `host` | `pi1` | Run the node on a registered remote host ([Hosts](hosts.md)). Default: `local`. |

### Health checks

```yaml
healthcheck:
  cmd: pg_isready -h localhost     # run with /bin/sh -c inside the container; exit 0 = healthy
  interval: 2s                     # default 2s
  timeout: 5s                      # default 5s
  retries: 30                      # failures in a row before "unhealthy" (default 30)
  startPeriod: 10s                 # failures don't count during this (default 0)
```

Without a health check, a node is ready as soon as it runs, or once its image's own `HEALTHCHECK` passes. Catalog services come with one. `up` fails fast, with the node's last log lines, if a node exits or turns unhealthy. `--timeout` (default 5m) bounds the whole start.

## Build from code

```yaml
build:
  path: ./services            # a local folder, relative to the spec
  # git: https://github.com/user/repo   # or a public git repository
  # ref: v1.2                           #   branch, tag or commit
  dir: orders                 # build context inside the folder or repository (default: its root)
  dockerfile: Dockerfile      # relative to the context (default: Dockerfile)
  args: { PYTHON_VERSION: "3.12" }
```

Every `up` rebuilds. BuildKit's cache makes unchanged builds take a second. Build output is shown on failure, and `envforge build` shows it in full. `.dockerignore` is honoured. Several nodes can share one image: build the same folder and give each node a different `command`, as the microservices blueprint does.

For a node on a remote host, the image is built **on that host**, for its CPU architecture. A Raspberry Pi builds arm64 images natively ([ADR-0040](../adr/0040-build-on-the-target-host.md)).

## Variables

`${VAR}` and `${VAR:-default}` are replaced anywhere in the spec. Values come from your shell first, then from a `.env` file next to the spec, as in Docker Compose. Use them to keep passwords out of the spec:

```sh
# .env (don't commit it)
PG_PASSWORD=s3cret
```

An undefined variable without a default is an error.

## The catalog

```sh
envforge catalog list              # kafka, postgres, redis, nginx
envforge catalog show postgres     # params, docs, and the node it expands to
```

A service is a template. `service: postgres` with `params: {database: analytics}` expands into a normal node: image, environment, health check, a `<node>-data` volume, and, for most services, a Prometheus exporter node named `<node>-exporter` (`params: {exporter: "false"}` skips it). Any field you set on the node overrides the template's.

Your own templates go in `~/.envforge/catalog/<name>/template.yaml`. The format is described in [catalog/README.md](../../catalog/README.md).

## Commands that use the spec

| Command | Needs |
|---------|-------|
| `validate`, `plan`, `build`, `up` | The spec (`-f`, default `./envforge.yaml`) |
| `status`, `logs`, `exec`, `down`, `chaos`, `snapshot`, `experiment` | Only the environment's name: from the spec, or `--env <name>` |
