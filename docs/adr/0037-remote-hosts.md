# 0037. Remote hosts: registry, SSH transport, fallback addresses

- **Status**: Accepted
- **Date**: 2026-11-29
- **Resolves**: OQ3 (wired or Wi-Fi)

## Context

Phase 4 runs nodes on Raspberry Pis. [ADR-0008](0008-docker-over-ssh-for-remote-hosts.md) chose plain Docker Engine reached over SSH, with no agent. The user's Pi (one for now, more later) runs Bookworm with Docker installed, is on Wi-Fi today, and may move to Ethernet later. No Pi is on the LAN while this is built.

## Decision

- **Registry**: hosts live in `<ENVFORGE_HOME>/hosts.yaml`, not in environment specs. A host is a property of the lab, shared by every environment. The file is managed by `envforge host add|list|check|remove`, safe to edit by hand, and decoded strictly. Each host has a `name` (a DNS label; `local` is reserved for the machine running envforge), one or more `ssh` targets, an optional `identityFile`, and a `reserve`: memory kept free for the OS and agents, 300Mi by default ([ADR-0016](0016-raspberry-pi-3b-constraints.md)).
- **Fallback addresses**: `ssh` is a list, tried in order, e.g. `[pi@192.168.1.61, pi@192.168.1.60]` for Ethernet first and Wi-Fi as a fallback. Moving the Pi between Ethernet and Wi-Fi then needs no reconfiguration. `doctor` says when the preferred address didn't answer.
- **Transport**: like the Docker CLI's `ssh://` hosts, envforge runs `ssh <target> docker system dial-stdio` and uses the process's stdin/stdout as the connection to the remote Docker API (a `net.Conn` over the subprocess). It uses the system ssh client, so your `~/.ssh/config`, agent and keys apply, and on Windows the built-in OpenSSH works. The ssh options are `BatchMode=yes` (never prompt), `StrictHostKeyChecking=accept-new` (trust on first use, refuse a changed key) and `ConnectTimeout=5`.
- **Fast fallback**: before going through ssh, envforge probes the target's TCP port with a 2s timeout. A refused port on Windows cost about 8s through ssh (Windows retries refused connections, and the Docker client pings twice); with the probe it costs about 0.35s. Addresses that don't resolve are left to ssh, because they may be aliases from `~/.ssh/config`.
- **`host check`** reports the Docker version, OS, kernel, platform (`linux/arm64`), CPUs, memory (also what is left for nodes after the reserve) and the cgroup version, with warnings: 32-bit ARM, cgroup v2 (`chaos stress` needs `--neighbor`) and less than 2 GiB of memory.
- **Test harness**: [`test/remote-host`](../../test/remote-host/README.md) is a Docker-in-Docker container with sshd, a separate Docker daemon reached over SSH. It stands in for a Pi until one is available. It doesn't cover ARM or Wi-Fi.

## Consequences

- Nothing runs on the Pi except Docker and sshd, and every SSH feature (agents, jump hosts, config aliases) works unchanged.
- Each Docker API connection is one ssh process. A healthy connection costs about 0.3s on the LAN.
- The addresses in `ssh` are also where other hosts will reach the Pi's published ports (port-routed networking, [ADR-0009](0009-cross-host-networking.md)), so they should be stable: a DHCP reservation, or mDNS names (`raspberrypi.local`) that follow the Pi across interfaces.
- Registering a host doesn't change anything on it. Placement, images and agents are later Phase 4 steps.
