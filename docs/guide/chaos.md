# Chaos and experiments

Distributed systems are interesting when things go wrong. envforge injects failures into running nodes, and turns "what happens if…" into experiments with a verdict.

## Faults

```sh
envforge chaos latency kafka 200ms                 # every TCP response of kafka 200ms slower
envforge chaos latency warehouse 50ms --jitter 20ms
envforge chaos loss processor 10                   # drop 10% of the packets processor sends
envforge chaos partition processor                 # cut processor off from every other node
envforge chaos partition processor kafka,warehouse # ... or only from these
envforge chaos pause processor                     # freeze it: connections stay open, nothing answers
envforge chaos kill processor                      # SIGKILL, like a crash or a power cut
envforge chaos stress processor --cpu 2 --memory 128Mi   # compete for the node's own limits
envforge chaos restart processor                   # a graceful restart (not timed)
```

Every fault **lasts one minute by default** and then reverts itself (`--duration 5m`; `--duration 0` lasts until healed). A killed node is started again at the end. Faults run in small helper containers, so they revert even if envforge itself is stopped.

```sh
envforge chaos list              # active faults and when they end
envforge chaos heal              # revert everything now, and start nodes that are down
envforge chaos heal processor    # just one node
```

While the platform runs, every fault is an annotation on the dashboards, and `envforge history` records it.

### What each fault really does

| Fault | Mechanism | Notes |
|-------|-----------|-------|
| `latency` | The node's TCP traffic is redirected through a delaying proxy, and existing connections are reset so they reconnect through it. | TCP only. Only the node's **responses** are delayed, not its own outgoing requests. `--ports` limits it to some ports. |
| `loss` | iptables drops a random share of the packets the node sends. | TCP retransmits, so expect latency spikes rather than errors. |
| `partition` | iptables drops packets between two groups of nodes, in both directions. | Only between nodes on the same host, for now. |
| `pause` | `docker pause` freezes every process. | Peers see timeouts, not refused connections: a classic way to find missing timeouts. |
| `kill` | SIGKILL, with no graceful shutdown. | Started again after the duration. |
| `stress` | CPU workers and/or resident memory inside the node's own limits. | Expect throttling, slow responses or an OOM kill. On cgroup v2 hosts (most Pis) use `--neighbor`, which loads the whole host instead. |

A fault hits **every** client of the node, including ones you might not think of. With latency on Kafka, the Kafka exporter slows down too, its scrapes time out, and the consumer-lag graph goes blank for the duration of the fault. Ask yourself whether your monitoring would see the problem it's meant to see.

Network faults are emulated without `tc netem`, because Docker Desktop's kernel doesn't include it. Read [ADR-0034](../adr/0034-chaos-faults.md) and [ADR-0035](../adr/0035-partition-and-stress.md) for the details.

## Experiments

An experiment states a hypothesis and checks it against metrics:

```yaml
apiVersion: envforge/v1
kind: Experiment
name: users-latency
description: A slow dependency slows the caller down without breaking it.

steadyState:                     # must hold before the faults, and again after healing
  - name: orders succeed
    query: sum(rate(orders_requests_total{env="$env", code="201"}[30s]))
    above: 1

faults:                          # injected together
  - latency: { node: users, delay: 300ms }
duration: 60s

during:                          # the hypothesis, checked while the faults are active
  - name: no order fails because users is slow
    query: sum(rate(orders_requests_total{env="$env", code="503"}[30s])) or vector(0)
    below: 0.01                  # at every sample
  - name: the fault is real
    query: histogram_quantile(0.95, sum by (le) (rate(orders_downstream_duration_seconds_bucket{env="$env"}[30s])))
    above: 0.25
    eventually: true             # at least once

recovery:
  within: 90s                    # steady state again within 90s of healing
```

```sh
envforge experiment validate experiments/users-latency.yaml
envforge experiment run experiments/users-latency.yaml          # needs the platform
```

The run goes like this:

1. **Steady state.** Wait up to `steadyTimeout` (default 60s) for the `steadyState` checks to pass. If they don't, the run is ABORTED and nothing is injected.
2. **Faults.** Inject them for `duration`.
3. **Hypothesis.** After a `grace` period (default 15s, so metrics can react), evaluate the `during` checks.
4. **Heal.** Faults are always healed, even on errors or Ctrl+C.
5. **Recovery.** Wait up to `recovery.within` (default 2m) for the steady state to return.

The verdict is **PASSED** or **FAILED**, with the reason. A report is saved in `~/.envforge/experiments/`, and the run appears in `history`.

Each check is a PromQL query returning one number, compared with `above` and/or `below`. `$env` is replaced by the environment's name. A check that should become true at some point (e.g. "the lag grows") uses `eventually: true`. Fault types and fields:

| Fault | Fields |
|-------|--------|
| `latency` | `node`, `delay`, `jitter`, `ports` |
| `loss` | `node`, `percent` |
| `partition` | `nodes`, `from` (default: every other node) |
| `stress` | `node`, `cpu`, `memory`, `neighbor` |
| `pause`, `kill` | `node` |

The blueprints include experiments to start from. The [ETL experiments](../../examples/etl-pipeline/experiments/README.md) explain what each one teaches. The [microservices README](../../examples/microservices/README.md) tells how its experiment failed at first, and why: a closed-loop traffic generator hides latency.
