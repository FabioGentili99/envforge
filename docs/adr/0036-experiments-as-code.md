# 0036. Chaos experiments as code

- **Status**: Accepted
- **Date**: 2026-11-29

## Context

`envforge chaos` ([ADR-0034](0034-chaos-faults.md), [ADR-0035](0035-partition-and-stress.md)) injects single faults, and a human watches the dashboards. Chaos engineering proper states a hypothesis first, then checks it against measurements: steady state, a fault, and expected behaviour during and after it. Writing that down makes an experiment repeatable, reviewable and usable in CI.

## Decision

- **Format**: a YAML file with `apiVersion: envforge/v1` and `kind: Experiment`, decoded strictly (unknown fields are errors), with every validation error reported at once:

  | Field | Meaning |
  |---|---|
  | `steadyState` | PromQL checks (`query` plus `below` or `above`) that hold when the system is healthy |
  | `steadyTimeout` | how long to wait for the steady state before giving up (default 60s) |
  | `faults`, `duration` | faults (the `chaos` commands as YAML), injected together for `duration` |
  | `during`, `grace` | the hypothesis: checks sampled while the faults are active, from `grace` (default 15s) on; each must hold at every sample, or with `eventually: true` at least once |
  | `recovery.within` | the steady state must return within this time after healing (default 2m) |

  `$env` in queries is replaced by the environment name. A query must return a single number: aggregate it.
- **Run**: `envforge experiment run <file>` waits for the steady state, and aborts without touching anything if it never holds. It then injects the faults, samples the `during` checks every 5s and heals. It measures the time until the steady state holds again, reports pass, fail or abort with the worst (or, for `eventually`, best) value of each check, and exits 1 unless the experiment passed.
- **Faults never leak**: faults are injected with a lifetime of `duration + grace + 1m`, so they revert themselves even if envforge dies, and the runner heals them explicitly, also after Ctrl+C.
- **Record**: the report is saved as JSON in `<ENVFORGE_HOME>/experiments/` and summarised in `envforge history` ("kafka-latency: passed, recovered in 5s"). The fault helpers' lines put the experiment on the dashboards as annotations.
- **"Eventually" checks prove the fault worked.** An experiment whose fault silently did nothing would pass every "stays healthy" check. Each example therefore also asserts the fault's effect (flushes slow down, lag builds up), so a broken injection fails the experiment.

## Consequences

- The ETL example ships three experiments, all passing against the real pipeline: `kafka-latency` (recovered in 5s), `processor-crash` (lag up to 504, recovered in 15s) and `warehouse-loss` (flush p95 up to 2.1s, nothing skipped, recovered in 55s).
- The measured recovery time includes the queries' own lag: a check over `rate(...[1m])` remembers the fault for up to a minute. Short windows give truer recovery times. `warehouse-loss`'s 55s is mostly its 1m window.
- Experiments need the platform, because the checks are PromQL. The runner verifies Prometheus is reachable before starting.
- There is no JSON Schema for experiment files yet, and no multi-step experiments (fault A, then fault B). Both are possible extensions of the same format.
