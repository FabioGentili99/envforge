# envforge

> Forge multi-node test environments for distributed systems, on your laptop and your Raspberry Pis.

[![CI](https://github.com/FabioGentili99/envforge/actions/workflows/ci.yml/badge.svg)](https://github.com/FabioGentili99/envforge/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

> **Status: early development.** Single-host environments work (Phase 1 complete); observability, chaos testing and Raspberry Pi hosts are next. See the [roadmap](docs/roadmap.md).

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
name: etl-lab
nodes:
  - name: source-orders
    build: { git: https://github.com/<user>/order-generator }
    dependsOn: [kafka]
  - name: kafka
    service: kafka
    resources: { cpus: 2, memory: 2Gi }
  - name: processor
    build: { git: https://github.com/<user>/stream-processor }
    dependsOn: [kafka, warehouse]
  - name: warehouse
    service: postgres
    ports: ["5432:5432"]
```

```sh
envforge up        # build, create, start in order, register monitoring
envforge status    # nodes, health, endpoints
envforge chaos latency kafka 200ms --duration 2m
envforge down
```

Runnable examples: [`examples/`](examples/README.md). Where it is heading: [`docs/vision/etl-pipeline.yaml`](docs/vision/etl-pipeline.yaml).

## Try it

Requires Go and a running Docker daemon.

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

## Documentation

- [Architecture](docs/architecture.md)
- [Architecture Decision Records](docs/adr/README.md)
- [Roadmap](docs/roadmap.md)
- [Contributing](CONTRIBUTING.md)

## License

[MIT](LICENSE)
