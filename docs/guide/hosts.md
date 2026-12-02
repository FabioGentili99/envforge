# Raspberry Pis and other hosts

An environment can spread over several machines. Your computer is the host `local`, and any Linux machine running Docker that you reach over SSH can be added: Raspberry Pis, an old laptop, a VM. Nothing envforge-specific is installed on them: envforge drives their Docker through SSH.

> The multi-host code is tested against a containerized stand-in host (`test/remote-host`). Validation on a real Raspberry Pi 3B is the last open item of the roadmap. Reports from real Pis are very welcome.

## Prepare a host

On each Pi (or other Linux host):

1. Use a **64-bit OS**, e.g. Raspberry Pi OS Lite (64-bit) Bookworm. envforge's images and builds target arm64, and `host check` warns about 32-bit systems ([ADR-0016](../adr/0016-raspberry-pi-3b-constraints.md)).
2. Install Docker (`curl -fsSL https://get.docker.com | sh`) and let your user run it without sudo: `sudo usermod -aG docker $USER`, then log in again.
3. Set up key-based SSH from your computer: `ssh-copy-id pi@192.168.1.60`.
4. Make sure memory limits work. If `docker info` warns about missing memory limit support, add `cgroup_enable=memory cgroup_memory=1` to the single line in `/boot/firmware/cmdline.txt` and reboot. `envforge host check` warns about this too.

## Register it

```sh
envforge host add pi1 pi@192.168.1.61 pi@192.168.1.60     # Ethernet first, Wi-Fi as fallback
envforge host check pi1        # Docker version, architecture, memory, cgroups, warnings
envforge host list
```

The SSH targets are tried in order, and an unreachable one is skipped quickly (a TCP probe comes before SSH). `--identity` picks a key, and `--reserve 500Mi` keeps more memory free for the OS (default 300Mi). Hosts are stored in `~/.envforge/hosts.yaml`, which you can also edit by hand:

```yaml
hosts:
  - name: pi1
    ssh: [pi@192.168.1.61, pi@192.168.1.60]
    reserve: 300Mi
    # address: 192.168.1.60    # where other hosts reach pi1's ports (default: the SSH address that answered)
# localAddress: 192.168.1.10   # where hosts reach this computer's ports (default: worked out per host)
```

## Place nodes

```yaml
nodes:
  - name: kafka                 # on your computer: heavy JVM
    service: kafka
    ports: ["9092:9092"]        # published with the same number: pi1's nodes reach it as kafka:9092
  - name: sensor
    host: pi1                   # on the Pi
    build: { path: ./sensor }   # built on the Pi, natively for arm64
    dependsOn: [kafka]
    resources: { memory: 64Mi }
```

`validate` and `up` check placement before anything starts:

- the host is registered;
- every node on a remote host declares `resources.memory`, and they all fit in the host's memory minus its reserve;
- a node that nodes on **other** hosts depend on publishes its ports with the **same number** on all interfaces (`9092:9092`).

### How nodes find each other

On one host, nodes resolve each other through Docker's DNS. Across hosts, envforge maps the names of nodes on other hosts to their host's IP (`kafka → 192.168.1.10`), and traffic goes through the published port. So `kafka:9092` works from every node, wherever kafka runs. Nodes also get `ENVFORGE_HOST_IP`, the address other hosts reach them at, for software that must advertise its own address (Kafka's `advertised.listeners`, for example). [ADR-0039](../adr/0039-multi-host-environments.md) explains the design.

Your computer's firewall must let the hosts reach the ports your local nodes publish. Windows asks the first time Docker publishes a port.

Everything else works across hosts as on one: `status` shows a HOST column, `logs` and `exec` reach remote nodes, chaos faults and snapshots work there. The only exception is partitions, which are limited to nodes on the same host for now.

## Monitoring a host

```sh
envforge host bootstrap pi1        # one Alloy agent on the Pi: container and host metrics, logs, temperature
envforge host unbootstrap pi1
```

The agent (160 MiB) pushes to your computer's platform, so start the platform first. If you register your first host while the platform runs, restart it (`envforge platform down && envforge platform up`): it then accepts connections from the network, not just from localhost. The Pi then appears on the dashboards, with temperature and CPU frequency, and the HostTemperatureHigh alert fires above 75 °C.

## A Raspberry Pi 3B in practice

A Pi 3B has 1 GiB of memory and a slow SD card. It runs small services well: sensors, producers, Redis, nginx, Python apps. Keep Kafka, Postgres and other JVM or database workloads on your computer. `host check` warns below 2 GiB. Prefer Ethernet: Wi-Fi works, but adds latency and jitter of its own, which matters when you measure the effect of injected faults.

## Remove a host

```sh
envforge host remove pi1       # unregister; nothing on the Pi is changed
```
