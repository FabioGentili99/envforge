# 0034. Chaos faults: self-reverting helpers, latency without netem

- **Status**: Accepted
- **Date**: 2026-11-29
- **Amends**: [ADR-0012](0012-chaos-via-sidecar-containers.md)

## Context

ADR-0012 planned to inject network faults with `tc netem` from a helper container that shares the node's network namespace, and assumed the kernel supports it. A spike on Docker Desktop showed it doesn't: its WSL2 kernel (5.15.146.1-microsoft-standard-WSL2) is built without `CONFIG_NET_SCH_NETEM`, `TBF` or `HTB`, and without the NFQUEUE target and socket destroy (`ss -K`). What it does have is iptables with the `statistic` match, `REDIRECT`, conntrack, and Python 3 in the `nicolaka/netshoot` image.

Faults must also never outlive the experiment, even when the CLI is interrupted.

## Decision

- **Every fault is a helper container** labelled `envforge.chaos=<kind>`, `envforge.chaos.target`, `envforge.chaos.spec` and `envforge.chaos.until`, named `<env>-chaos-<kind>-<node>`. A helper applies its fault, waits for `--duration` (default 1m; 0 means until healed), then reverts the fault. It also reverts on SIGTERM. So the CLI returns immediately, `chaos list` reads the labels ([ADR-0013](0013-state-in-sqlite-with-labels-as-truth.md)), and `chaos heal` just stops the helpers.
- **Helpers are not nodes**: they have no `envforge.node` label, so `status`, `list`, `logs` and `doctor` ignore them. `down` stops them first, which reverts their faults, then stops the nodes ([ADR-0030](0030-graceful-ordered-shutdown.md)).
- **Faults**:

  | Command | Mechanism |
  |---|---|
  | `latency <node> 200ms [--jitter] [--ports]` | iptables `REDIRECT` of the node's listening ports to a transparent Python proxy in the helper, which delays every response. `conntrack -D` resets existing connections so they reconnect through the proxy; on revert they reconnect directly |
  | `loss <node> 10` | iptables `statistic --mode random` DROP on the node's outgoing packets |
  | `pause <node>` | `docker pause`, then `docker unpause`, from a `docker:cli` helper with the Docker socket |
  | `kill <node>` | `docker kill` (SIGKILL), then `docker start` after the duration, or on heal |
  | `restart <node>` | graceful stop and start, with no helper |
  | `heal [node]` | stops the active helpers, then starts nodes that are not running |

- **One agent script**: network faults run [`internal/chaos/agent.py`](../../internal/chaos/agent.py), embedded in the binary and passed to `python3 -c`. Rules live in dedicated `ENVFORGE_*` iptables chains, so cleanup never touches other rules.
- **Conflicts**: there is one fault of each kind per node, and pause and kill exclude each other. Latency and loss combine.
- **Observability**: each helper logs `envforge-chaos injected …` and `… reverted …`. Alloy labels these lines `chaos=<kind>` and `node=chaos-<kind>-<target>`, and the environment and ETL dashboards show them as annotations. Chaos actions are also recorded in `envforge history`. A reverted helper is kept, shown as "reverted" in `chaos list`, until the next fault of the same kind on that node or `down`, so its last lines get shipped.

## Consequences

- Latency works on Docker Desktop, the Pis and any Linux host with the same code. Its limits: TCP only; it delays the node's *responses* (round-trip time + delay, like netem on the node's egress), not the node's own outgoing requests; and every existing connection to the node is reset once when the fault starts and once when it ends. That reset is a fault in itself, and clients must reconnect.
- There is no bandwidth limit and no packet reordering or duplication: those need tc qdiscs the Docker Desktop kernel lacks. They can be added later for Linux hosts, where netem exists.
- The first real experiments found two bugs. **Pause** (15s, longer than the processor's 10s Kafka session) crashed the ETL processor: its offset commit failed with `_ASSIGNMENT_LOST`. The processor now logs it, counts it (`etl_commit_failures_total`) and continues. That is at-least-once: the batch is processed again. **Latency** (200ms on Kafka) raised the processor's p95 flush from about 80ms to 240ms without changing throughput.
- A helper killed with SIGKILL (e.g. `docker rm -f`) can't revert its fault. `envforge down` and `up` always restore a clean state.
