# 0040. Build images on the host that runs them

- **Status**: Accepted
- **Date**: 2026-11-29
- **Supersedes**: [ADR-0007](0007-multi-arch-images-and-local-registry.md) (cross-builds and a local registry)

## Context

Nodes built from code (`build:`) need an image for their host's platform: arm64 on a Raspberry Pi. ADR-0007 planned cross-builds on the PC (QEMU emulation) pushed to a local registry, from which the Pis would pull, with each Pi's Docker daemon reconfigured to trust it. The alternatives considered:

| | Option | Weak spots |
|---|---|---|
| A | **Build on the target host** (chosen) | the host's CPU and RAM: fine for interpreted code and prebuilt wheels; slow on a Pi 3B for heavy compiles |
| B | Cross-build on the PC, `docker save \| ssh docker load` | emulation 5–20× slower for compiles; the whole image crosses the network on every deploy (Wi-Fi) |
| C | Cross-build, local registry (ADR-0007) | Pi daemon configuration (insecure registry or TLS), one more platform service |
| D | The Pi as a remote buildx builder | more moving parts; essentially A |
| E | CI (GitHub Actions) → registry → pull | a commit and a CI run per change: too slow to experiment |
| F | No build: stock base image + code at start | contradicts "code is delivered as images" ([ADR-0005](0005-yaml-as-source-of-truth.md)) |

envforge is meant to be public: other users may have a Pi 4 or 5, or other ARM boards, where native builds are fast.

## Decision

- **Build where the node runs.** For a node on a remote host, envforge runs the build on that host over ssh, with the same transport as `exec` ([ADR-0039](0039-multi-host-environments.md)). The image is native for the host's platform and lands directly in the daemon that runs it, so nothing is emulated and no image is transferred.
- **Contexts**: a local folder (`build.path`) is streamed as a tar archive on stdin to `docker build -`. It honours `.dockerignore` exactly as Docker does (`moby/patternmatcher`), and gives files Unix permissions even when built from Windows (scripts stay executable). A git repository (`build.git`) is passed as a URL and the host fetches it itself.
- **Builder on the host**: `docker buildx build --load` when the host has the buildx plugin, otherwise the legacy `docker build`. Debian's `docker.io` package (Raspberry Pi OS) has no buildx; Docker's own packages do. The check runs per build, and `host check` reports which one a host uses.
- **Same image names** as local builds (`envforge/<env>-<node>:latest`). `envforge build` and `up` route each build node to its host's builder, and `up` keeps building in parallel before anything is created.
- **Open for later**: a per-node `build.on: local` (option B) for code too heavy to compile on a small host, and a registry (option C) once several hosts need the same image. Neither changes the spec format for existing users.

## Consequences

- No configuration on the Pi beyond what [ADR-0037](0037-remote-hosts.md) needs (Docker and ssh), and nothing to install on the PC.
- Tested with the stand-in host: the ETL sensor source was built on it from a local folder (57s, cached afterwards), a GitHub repository was fetched and built by it (1m30s), and the built sensor delivered readings to Kafka on the PC. With buildx removed, the legacy builder took over.
- Build speed is the host's: a Pi 3B builds Python images with prebuilt arm64 wheels in minutes, but compiling native code can be slow, and a build can exhaust 1 GB of RAM. The build runs before the nodes start, so it doesn't compete with them.
- Built images stay on the host. Cleaning them up on remote hosts (`doctor --images`) is still local-only.
- The legacy builder prints a deprecation warning. Hosts should eventually install `docker-buildx-plugin`, and `host check` says so.
