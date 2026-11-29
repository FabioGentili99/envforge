# Stand-in remote host

A container that behaves like a remote Docker host: its own Docker daemon (Docker-in-Docker),
reached over SSH. It lets you develop and test multi-host features without a Raspberry Pi
([ADR-0037](../../docs/adr/0037-remote-hosts.md)). It is amd64, so it doesn't replace testing on a real Pi.

```sh
ssh-keygen -t ed25519 -N "" -f ~/.ssh/envforge-test                 # a throwaway key
docker build -t envforge/remote-host test/remote-host
docker run -d --name fake-pi --privileged -p 2222:22 \
  -e AUTHORIZED_KEY="$(cat ~/.ssh/envforge-test.pub)" envforge/remote-host

envforge host add fake-pi root@localhost:2222 --identity ~/.ssh/envforge-test
envforge host check fake-pi
```

Remove it with `envforge host remove fake-pi` and `docker rm -f fake-pi`.
`--privileged` is required by Docker-in-Docker; use this only on your own machine.

## A two-host environment

[edge.yaml](edge.yaml) splits an environment between this machine and the stand-in, with traffic
in both directions by name: a producer on `fake-pi` writes to `kafka:9092` on Docker Desktop, and a
client on Docker Desktop increments a counter in a Redis on `fake-pi` (`buffer:6380`).

Docker Desktop is not a LAN, so two addresses that envforge normally works out itself must be set
(ADR-0039): both directions go through `host.docker.internal`, and the stand-in must also publish
the port its node publishes (`-p 6380:6380`).

```sh
docker run -d --name fake-pi --privileged -p 2222:22 -p 6380:6380 \
  -e AUTHORIZED_KEY="$(cat ~/.ssh/envforge-test.pub)" envforge/remote-host
docker run --rm alpine getent hosts host.docker.internal        # e.g. 192.168.65.254
```

```yaml
# ~/.envforge/hosts.yaml
localAddress: 192.168.65.254          # where fake-pi reaches this machine's published ports
hosts:
- name: fake-pi
  ssh: [root@localhost:2222]
  identityFile: ~/.ssh/envforge-test
  reserve: 7180Mi                     # leave ~600Mi for nodes, like a Raspberry Pi 3B
  address: 192.168.65.254             # where this machine reaches fake-pi's published ports
```

With a real Pi on the LAN, neither address is needed.

## Builds on the remote host

[edge-build.yaml](edge-build.yaml) builds the ETL example's sensor source on `fake-pi` from this
repository's folder, and a public GitHub repository fetched by `fake-pi` itself (ADR-0040). The
sensor then sends readings to Kafka on Docker Desktop. To try the fallback for hosts without buildx:
`docker exec fake-pi mv /usr/local/libexec/docker/cli-plugins/docker-buildx /tmp/`.

## The agent

`envforge platform up` (it binds to the LAN once a host is registered), then
`envforge host bootstrap fake-pi`: the stand-in's container and host metrics, its nodes' `/metrics`
and their logs reach the platform with `host="fake-pi"`. Chaos faults work on its nodes too.
