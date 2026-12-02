# envforge

> Forge multi-node test environments for distributed systems, on your laptop and your Raspberry Pis.

[![CI](https://github.com/FabioGentili99/envforge/actions/workflows/ci.yml/badge.svg)](https://github.com/FabioGentili99/envforge/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

> **Status: early development.** Single-host environments, their observability and chaos testing work (Phases 1-3 complete: metrics, logs, alerts, dashboards, fault injection, experiments); Raspberry Pi hosts are next. See the [roadmap](docs/roadmap.md).

envforge turns a single YAML file into a running distributed system: N containerized nodes with their own
resources, software and code, on a shared network with DNS, plus metrics, centralized logs, alerts and failure injection.
It is built for **learning and experimenting**: data pipelines, microservices, web apps.

## Features (planned)

- **Declarative environments**: one `envforge.yaml` describes nodes, resources, software and networking
- **Code from git, built as images**: multi-arch builds for amd64 and arm64 (Raspberry Pi)
- **Service catalog**: Kafka, Postgres, Redis, Nginx, ... with health checks and dashboards included
- **Dependency-aware startup**: `dependsOn` + health checks
- **Multi-host**: local machine + Raspberry Pis, nodes reach each other by name across hosts
- **Observability out of the box**: Prometheus, Grafana, Loki, Alertmanager, with history kept after teardown
- **Chaos testing**: latency, packet loss, partitions, kill/pause nodes
- **Editor support**: JSON Schema for autocompletion and validation in VS Code (`envforge schema`)
- **Snapshots and blueprints**, CLI + local Web UI

## Example

```yaml
apiVersion: envforge/v1
name: etl
nodes:
  - name: source-orders
    build: { path: ./sources/orders }     # or { git: https://github.com/... }
    dependsOn: [kafka]
    healthcheck: { cmd: test -f /tmp/healthy }
  - name: kafka
    service: kafka                        # from the built-in catalog
    ports: ["29092"]
  - name: processor
    build: { path: ./processor }
    dependsOn: [kafka, warehouse]         # starts once both are healthy
  - name: warehouse
    service: postgres
    params: { user: etl, password: "${PG_PASSWORD:-etl}", database: analytics }
    volumes: ["./init:/docker-entrypoint-initdb.d:ro"]
```

```sh
envforge up        # build, create, start in dependency order
envforge status    # nodes, health, endpoints
envforge chaos latency kafka 200ms --duration 2m   # every response of kafka 200ms slower
envforge down
```

This is a trimmed version of the runnable [ETL example](examples/etl-pipeline/README.md); all examples are in [`examples/`](examples/README.md). Where it is heading: [`docs/vision/etl-pipeline.yaml`](docs/vision/etl-pipeline.yaml).

## Try it

Requires Go and a running Docker daemon.

```sh
go build -o bin/envforge ./cmd/envforge
./bin/envforge blueprint list                     # etl-pipeline, microservices, web-app
./bin/envforge init microservices myshop          # a runnable starter project
cd myshop && ../bin/envforge up
```

Or run the examples in place:

```sh
go build -o bin/envforge ./cmd/envforge
./bin/envforge plan   -f examples/hello-deps/envforge.yaml   # dependency waves
./bin/envforge up     -f examples/hello-deps/envforge.yaml   # db first, app once db is healthy
./bin/envforge logs   -f examples/hello-deps/envforge.yaml --follow
./bin/envforge exec   -f examples/hello-deps/envforge.yaml db psql -U postgres
./bin/envforge status -f examples/hello-deps/envforge.yaml
./bin/envforge down   -f examples/hello-deps/envforge.yaml
./bin/envforge list                                            # all environments
./bin/envforge doctor                                          # check setup, find leftovers
```

Metrics and logs for every environment on the host (Prometheus, Loki, Grafana; history kept after `down`):

```sh
./bin/envforge platform up        # then open http://localhost:3000
./bin/envforge up -f examples/etl-pipeline/envforge.yaml       # prints its dashboard link
./bin/envforge down -f examples/etl-pipeline/envforge.yaml
./bin/envforge logs --env etl processor                        # still there, read from Loki
./bin/envforge alerts                                          # node down, memory near limit, Kafka lag...
./bin/envforge chaos pause --env etl processor -d 15s           # break something, watch dashboards and alerts
./bin/envforge experiment run --env etl examples/etl-pipeline/experiments/processor-crash.yaml   # hypothesis, fault, verdict
./bin/envforge snapshot save --env etl before-change               # and later: snapshot restore
./bin/envforge ui --open                                         # web UI: topology, logs, actions, spec editor
./bin/envforge platform down      # history is kept (--volumes deletes it)
```

Remote hosts (Raspberry Pis) over SSH, in progress (Phase 4):

```sh
./bin/envforge host add pi1 pi@192.168.1.61 pi@192.168.1.60   # Ethernet first, Wi-Fi as fallback
./bin/envforge host check pi1                                    # Docker, arm64, memory, cgroup version
./bin/envforge host bootstrap pi1                                # metrics, logs and temperature on the dashboards
```

## Documentation

- [Architecture](docs/architecture.md)
- [Architecture Decision Records](docs/adr/README.md)
- [Roadmap](docs/roadmap.md)
- [Contributing](CONTRIBUTING.md)

## License

[MIT](LICENSE)
