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
