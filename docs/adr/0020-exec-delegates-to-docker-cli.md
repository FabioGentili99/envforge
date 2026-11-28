# 0020. `envforge exec` delegates to the docker CLI

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

An interactive `exec` needs a TTY: raw terminal mode, window resize events, and stdin/stdout hijacking. Doing that correctly on Windows consoles and Unix terminals is a lot of code unrelated to the project's goals.

## Decision

`envforge exec <node> [cmd...]` checks that the node exists and is running, then runs `docker exec -i [-t] <container> <cmd...>`. `-t` is added only when stdin is a terminal, so piping works too.

## Consequences

- Interactive shells work everywhere Docker works, with almost no code.
- Requires the `docker` CLI on the PATH (always true with Docker Desktop or Docker Engine).
- Remote hosts (Phase 4) will need `docker --host ssh://...` or a Docker context. Revisit then.
