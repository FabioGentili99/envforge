# 0039. Multi-host environments: per-host clients, labels and port-routed names

- **Status**: Accepted
- **Date**: 2026-11-29

## Context

With hosts registered ([ADR-0037](0037-remote-hosts.md)) and placement checked ([ADR-0038](0038-node-placement.md)), `up`, `down`, `status`, `logs` and `exec` must work when an environment's nodes are spread over several Docker daemons. [ADR-0009](0009-cross-host-networking.md) chose port-routed networking: per-host bridges, ports published with the same number, and names of remote nodes mapped to their host's IP.

## Decision

- **One executor, several daemons**: the executor keeps the local client and one per remote host (`Executor.Remote`). Every container gets an `envforge.host` label, and every container ID the executor lists or creates is mapped to its daemon, so start, inspect, logs, stop and remove go to the right host without changing any internal API.
- **Per host**: each host used gets its own `envforge-<env>` bridge network. Named volumes live on the host of the node that mounts them (a Pi's data stays on the Pi), and images are pulled by the host that runs them, so a Pi pulls the arm64 variant of a multi-arch image. Builds for remote hosts are refused for now; they come with the images step.
- **Port-routed names**: in an environment that spans hosts, every node gets an `extra_hosts` entry for each node on another host, `kafka:192.168.1.10`. Nodes on the same host keep resolving each other through Docker's DNS. Nodes also get `ENVFORGE_NODE_NAME`, `ENVFORGE_HOST` and `ENVFORGE_HOST_IP` (where they are reachable from other hosts), for software that must advertise its own address.
- **Addresses**: a remote host is reached at its `address:` from `hosts.yaml`, or else at the resolved address of the ssh target that answered, so a Wi-Fi/Ethernet fallback carries over. Remote hosts reach this machine at `localAddress:`, or else at the local IP of the route towards them. Both must be IPv4, because `extra_hosts` takes IPs.
- **Commands without the spec**: `up` records remote nodes in the state database as `name@host`. `down`, `status`, `logs` and `exec` take the hosts from the spec when it describes the environment, otherwise from that record, so `envforge down --env edge` works from any folder. `status` shows a HOST column, `logs` merges nodes from all hosts, and `list` shows `2/2 +2 remote`.
- **Remote exec**: `exec` runs `docker exec` on the node's host over ssh, quoting every argument for the remote shell.

## Consequences

- Tested end to end against [test/remote-host](../../test/remote-host/README.md): a producer on the stand-in wrote to `kafka:9092` on Docker Desktop, a client on Docker Desktop updated a Redis on the stand-in at `buffer:6380`, and `down --env` (no spec) cleaned both hosts. A failed `up` rolls back on every host and shows the failing remote node's last log lines.
- Docker Desktop is not a LAN: the stand-in test needs both addresses set to `host.docker.internal`, and the stand-in must publish its nodes' ports. On a real LAN the defaults apply.
- The PC's firewall must let remote hosts reach the ports local nodes publish for them (Windows asks the first time Docker publishes a port).
- Not yet multi-host: chaos faults and the platform's scraping of remote nodes (agents, Phase 4 step 5), and `doctor`'s view of remote hosts beyond reachability.
