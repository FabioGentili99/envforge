# envforge

> Forge multi-node test environments for distributed systems, on your laptop and your Raspberry Pis.

[![CI](https://github.com/FabioGentili99/envforge/actions/workflows/ci.yml/badge.svg)](https://github.com/FabioGentili99/envforge/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

envforge turns one YAML file into a running distributed system: containerized nodes with their own resources, software and code, on a network where they find each other by name, even across machines. You also get metrics, centralized logs, alerts, failure injection, experiments and a web UI.

It is built for **learning and experimenting**: data pipelines, microservices, web apps. Watch what really happens when Kafka slows down, a database disappears, or a dependency starts timing out.

![The web UI: the ETL blueprint's topology with a latency fault on Kafka, and the processor's details](docs/images/web-ui-topology.png)

*The ETL blueprint in the web UI: Kafka has a 300ms latency fault (⚡), and the processor is selected.*

![Grafana: the ETL pipeline dashboard, with event latency and flush duration jumping when the fault starts](docs/images/grafana-etl.png)

*The same moment in Grafana. The dashed line marks the fault: event latency and flush duration jump. Consumer lag stops being reported, because the Kafka exporter is slowed down by the fault too.*

## Features

- **Declarative environments**: one `envforge.yaml` describes nodes, resources, dependencies, ports and volumes. It is validated strictly, with editor completion from a JSON Schema.
- **Your code, built as images**: from a local folder or a git repository. On a Raspberry Pi the image is built on the Pi itself.
- **Service catalog**: Kafka, Postgres, Redis and nginx, with health checks, exporters and dashboards included.
- **Dependency-aware startup**: nodes start in waves once their dependencies are healthy. A failed start is rolled back, and `down` stops nodes gracefully in reverse order.
- **Observability out of the box**: Prometheus, Loki, Grafana and Alertmanager. Logs stay readable after `down`, and your services' own metrics are collected automatically.
- **Chaos**: latency, packet loss, partitions, pause, kill, CPU and memory stress, all self-reverting and visible on the dashboards.
- **Experiments as code**: a hypothesis, faults and checks over metrics, with a PASSED or FAILED verdict.
- **Multi-host**: one environment spread over your computer and Raspberry Pis, over plain SSH, with no cluster to set up.
- **Snapshots**: save and restore an environment's data.
- **Blueprints**: runnable starter projects (`envforge init`).
- **Web UI**: an interactive topology, live logs, actions and a spec editor.
- **One binary**: for Windows, Linux and macOS, with nothing else to install besides Docker.

## Example

```yaml
apiVersion: envforge/v1
name: etl
nodes:
  - name: kafka
    service: kafka                        # from the built-in catalog
  - name: source-orders
    build: { path: ./sources/orders }     # or { git: https://github.com/... }
    dependsOn: [kafka]
  - name: processor
    build: { path: ./processor }
    dependsOn: [kafka, warehouse]         # starts once both are healthy
    metrics: { port: 8000 }               # scraped automatically
  - name: warehouse
    service: postgres
    params: { user: etl, password: "${PG_PASSWORD:-etl}", database: analytics }
    host: pi1                             # runs on a Raspberry Pi
    ports: ["5432:5432"]                  # same number: the processor reaches it as warehouse:5432
    resources: { memory: 256Mi }
```

```sh
envforge up                                         # build, create, start in dependency order
envforge chaos latency kafka 200ms --duration 2m    # every response of kafka 200ms slower
envforge experiment run experiments/kafka-latency.yaml
envforge ui --open                                  # topology, live logs, actions
envforge down
```

This is a variant of the runnable [ETL example](examples/etl-pipeline/README.md), with the warehouse moved to a Pi for illustration.

## Install

Download the archive for your system from the [releases page](https://github.com/FabioGentili99/envforge/releases), unpack it and put `envforge` on your PATH. You need Docker: Docker Desktop, or Docker Engine on Linux. Details, checksums and building from source are covered in [Install](docs/guide/install.md).

```sh
envforge version
envforge doctor                                 # is Docker ready?
envforge init microservices myshop && cd myshop
envforge up
```

## Documentation

- **[User guide](docs/guide/README.md)**:
  [install](docs/guide/install.md),
  [first environment](docs/guide/first-environment.md),
  [the spec](docs/guide/spec.md),
  [observability](docs/guide/observability.md),
  [chaos and experiments](docs/guide/chaos.md),
  [Raspberry Pis](docs/guide/hosts.md),
  [web UI](docs/guide/web-ui.md),
  [snapshots](docs/guide/snapshots.md),
  [troubleshooting](docs/guide/troubleshooting.md)
- [Examples](examples/README.md): small focused examples and the three blueprints
- [Related tools](docs/related-tools.md): Kurtosis, Compose, Pumba, Chaos Toolkit, Containerlab… and how envforge differs
- [Architecture](docs/architecture.md) and the [decision records](docs/adr/README.md): why it works the way it does
- [Roadmap](docs/roadmap.md) and [changelog](CHANGELOG.md)
- [Contributing](CONTRIBUTING.md)

## Status

Version 1 covers single-host and multi-host environments, observability, chaos, experiments, snapshots, blueprints and the web UI. Everything is tested against Docker Desktop on Windows. Multi-host is tested with a containerized stand-in for a Raspberry Pi; validation on a real Raspberry Pi 3B is the remaining item. Feedback from real Pis, Linux and macOS is welcome.

## License

[MIT](LICENSE)
