# Experiments

Chaos experiments for the ETL pipeline ([ADR-0036](../../../docs/adr/0036-experiments-as-code.md)).
Each one states a hypothesis, breaks something, and checks the hypothesis against the metrics.

```sh
envforge platform up
envforge up -f examples/etl-pipeline/envforge.yaml
envforge experiment run -f examples/etl-pipeline/envforge.yaml examples/etl-pipeline/experiments/kafka-latency.yaml
```

| Experiment | Fault | Hypothesis | Measured |
|---|---|---|---|
| [kafka-latency](kafka-latency.yaml) | +200ms on every Kafka response, 90s | flushes slow down but stay under 1s; throughput and lag hold | p95 0.45s, recovered in 5s |
| [processor-crash](processor-crash.yaml) | SIGKILL the processor, 40s | events wait in Kafka, then drain within 90s | lag up to 504, recovered in 15s |
| [warehouse-loss](warehouse-loss.yaml) | 30% packet loss on Postgres, 60s | flushes get much slower, nothing is lost | p95 up to 2.1s, recovered in 55s* |

\* mostly the 1-minute rate window of the "flushes are fast" query forgetting the slow samples.

A run looks like this:

```
Experiment kafka-latency on etl
✓ steady    events are processed: 11 (want > 5)
✓ steady    lag is low: 7 (want < 500)
✓ injected latency +200ms on etl/kafka
… observing for 1m30s (checks start after 15s)
✓ during    flushes take longer (the fault is real): best 0.45 (want > 0.2 at least once)
✓ during    flushes stay under a second: worst 0.45 (want < 1 throughout)
✓ during    throughput holds: worst 9.29 (want > 5 throughout)
✓ during    lag stays bounded: worst 43 (want < 1000 throughout)
… healing
✓ steady state again after 5s

PASSED  kafka-latency on etl (1m36s)
```

The exit code is 0 only if the experiment passed. The report is saved as JSON in
`~/.envforge/experiments/`, and `envforge history` keeps a one-line summary.

## Writing your own

```yaml
apiVersion: envforge/v1
kind: Experiment
name: my-experiment
description: optional
steadyState:              # must hold before the faults, and again after healing
  - name: lag is low
    query: sum(kafka_consumergroup_lag{env="$env"})   # $env = the environment; one number
    below: 500                                         # or: above: <n>
steadyTimeout: 60s        # how long to wait for it before aborting (default 60s)
faults:                   # injected together; one key per entry
  - latency:   { node: kafka, delay: 200ms, jitter: 50ms }
  - loss:      { node: warehouse, percent: 30 }
  - partition: { nodes: [processor], from: [kafka] }   # from: default every other node
  - stress:    { node: processor, cpu: 2, memory: 256Mi, neighbor: false }
  - pause:     { node: processor }
  - kill:      { node: processor }
duration: 60s             # how long the faults last
grace: 15s                # wait before the during checks start (default 15s)
during:                   # the hypothesis
  - name: throughput holds
    query: sum(rate(etl_events_processed_total{env="$env"}[30s]))
    above: 5              # must hold at every sample...
  - name: the fault is real
    query: sum(kafka_consumergroup_lag{env="$env"})
    above: 200
    eventually: true      # ...or at least once
recovery:
  within: 90s             # steady state again within this time after healing (default 2m)
```

Tips:
- Add an `eventually` check that proves the fault had an effect. Otherwise an injection that silently
  did nothing passes every "stays healthy" check.
- Use short rate windows (`[30s]`) in recovery-critical queries: a `[5m]` window remembers the fault
  for five minutes.
- Check a file without running it: `envforge experiment validate <file>`.
