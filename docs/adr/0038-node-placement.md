# 0038. Node placement: `host:`, memory budgets and cross-host port rules

- **Status**: Accepted
- **Date**: 2026-11-29
- **Amends**: [ADR-0015](0015-multi-host-designed-in-implemented-later.md) (hosts are not declared in the spec)

## Context

ADR-0015 planned `hosts:` in the spec and `node.host:`. [ADR-0037](0037-remote-hosts.md) then put hosts in a registry (`~/.envforge/hosts.yaml`), because a host belongs to the lab, not to one environment. Nodes still need to say where they run, and envforge should refuse placements that can't work *before* touching any host. A Pi 3B has about 600 MB for nodes, and port-routed networking ([ADR-0009](0009-cross-host-networking.md)) has rules of its own.

## Decision

- **`host:` on a node** names a registered host. The default is `local`, the machine running envforge. Specs contain no host definitions, so the same spec runs in any lab that registered a host of that name. Catalog expansion keeps the node's host, and an exporter runs on the same host as its service.
- **Static checks** run on every command that loads a spec (`validate`, `plan`, `up`, …), without connecting to anything:
  - the host must be registered;
  - a node on a remote host must declare `resources.memory`, or its budget can't be checked;
  - host ports must be unique **per host**, not per environment;
  - **cross-host dependencies**: if A depends on B and they run on different hosts, B must publish its ports with the **same number** on all interfaces (`9092:9092`, not `19092:9092` or `127.0.0.1:9092:9092`). Other hosts reach B as `B:<port>`, which will resolve to B's host IP.
- **Memory budget**: `plan` and `up` connect to the remote hosts the spec uses (in parallel) and compare the memory the nodes declare with the host's total memory minus its reserve. `up` refuses an over-budget placement. `plan` shows a table per host, and if a host is offline it shows the budget as unchecked instead of failing.
- **`up` with remote nodes** stops after these checks until multi-host `up` is implemented (the next Phase 4 step).

## Consequences

- Mistakes surface early, with the fix in the message: an unknown host lists the registered ones, a missing memory limit names the host, and a wrong port suggests the same-number form.
- The local host has no budget check: Docker Desktop's VM is large and local nodes often have no memory limit. `plan` shows the declared total.
- The budget counts declared limits, not actual use. That is the conservative choice on a 1 GB device: limits are what the kernel enforces.
- Images that don't exist for the remote host's platform (arm64) are not detected yet. That comes with the images step.
