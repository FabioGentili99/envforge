# envforge user guide

envforge turns one YAML file into a running distributed system: containers ("nodes") with their own resources, software and code, on a shared network where they reach each other by name. Around it you get metrics, centralized logs, alerts, failure injection, and a web UI. Nodes can run on your machine or on Raspberry Pis.

It is made for **learning and experimenting**: see how a data pipeline behaves when Kafka slows down, or what a slow dependency does to a microservice. It is not a production deployment tool. For that, use Kubernetes, Nomad or Docker Swarm.

## Chapters

1. [Install](install.md): download, verify, requirements
2. [Your first environment](first-environment.md): from a blueprint to a running system in five minutes
3. [The spec: `envforge.yaml`](spec.md): every field, with examples
4. [Observability](observability.md): dashboards, logs that outlive the environment, alerts, your own metrics
5. [Chaos and experiments](chaos.md): break things on purpose, and test hypotheses about it
6. [Raspberry Pis and other hosts](hosts.md): spread an environment over several machines
7. [The web UI](web-ui.md): topology, live logs, actions, spec editor
8. [Snapshots](snapshots.md): save and restore an environment's data
9. [Troubleshooting](troubleshooting.md): `doctor`, common errors, known limitations

## Concepts in one minute

| Term | Meaning |
|------|---------|
| **Environment** | A set of nodes described by one `envforge.yaml`, started with `envforge up`, removed with `envforge down`. Its name is the spec's `name`. |
| **Node** | One container. It's reachable by its name from the other nodes (`kafka:9092`), even across hosts. |
| **Service** | A ready-made node from the built-in catalog (`service: postgres`), with a health check, volumes and dashboards. |
| **Host** | A machine running Docker where nodes can run: `local` (yours) or a registered remote host such as a Raspberry Pi. |
| **Platform** | The shared monitoring stack (Prometheus, Loki, Grafana, Alertmanager) that watches every environment: `envforge platform up`. |
| **Fault** | A failure injected into a node (latency, packet loss, partition, pause, kill, stress). It reverts itself after its duration. |
| **Experiment** | A YAML file stating a hypothesis ("orders keep succeeding while users is slow"), the faults to inject, and checks over metrics. `envforge experiment run` gives a verdict. |
| **Blueprint** | A runnable starter project: `envforge init <blueprint>`. |

## Where things live

envforge keeps its files in `~/.envforge` (set `ENVFORGE_HOME` to use another folder):

| Path | What |
|------|------|
| `state.db` | Environments and their history (`envforge list`, `envforge history`) |
| `hosts.yaml` | Registered remote hosts |
| `platform/` | The monitoring platform's configuration, refreshed on every `platform up` |
| `catalog/` | Your own service templates, next to the built-in ones |
| `snapshots/` | Saved snapshots |
| `experiments/` | Experiment reports (JSON) |

Containers, networks and volumes carry `envforge.*` labels, so `envforge doctor` can always find what belongs to envforge.

## Getting help

Every command has `--help` with examples, e.g. `envforge chaos latency --help`. The design behind each feature is in the [architecture decision records](../adr/README.md).
