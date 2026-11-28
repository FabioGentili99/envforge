# 0025. Build node images with `docker buildx`

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

Nodes must run the user's own code, built as images (ADR-0007), from public git repositories or, while developing, from a local folder. Options:

1. Clone with a Go git library, tar the context, call the Engine `ImageBuild` API. The classic builder is deprecated, and BuildKit through the API needs a gRPC session: a lot of code.
2. Shell out to `docker buildx build`, which uses BuildKit, fetches git contexts itself, caches layers and supports multi-platform builds.

## Decision

- Option 2, the same delegation pattern as `exec` ([0020](0020-exec-delegates-to-docker-cli.md)). The `build.Builder` interface keeps the executor testable with a fake.
- Spec: `build: { git | path, ref, dir, dockerfile, args }`. Exactly one of `git` (https only, public) or `path` (relative to the spec). `dir` and `dockerfile` must stay inside the context.
- Git URLs become BuildKit git contexts `URL.git#ref:dir`. The `.git` suffix is added so BuildKit doesn't treat the URL as a tarball.
- Images are tagged `envforge/<env>-<node>:latest` and labelled like every envforge resource.
- **Every `up` rebuilds.** BuildKit's cache makes unchanged builds take seconds, and the running image always matches the code.
- Builds run in parallel (max 2) together with image pulls, **before** any resource is created. `up` captures build output and shows only its last 30 lines on failure. `envforge build [node...]` streams the full output.

## Consequences

- No git library and no registry for single-host use. Requires the docker CLI with buildx (bundled with Docker Desktop and recent Docker Engine).
- Supersedes the "clone with go-git" idea in the architecture draft. Multi-arch builds and pushing to the local registry (Phase 4) will add `--platform` and `--push` to the same command.
- Built images stay after `down`, which keeps the cache warm. Remove them with `docker image prune --filter label=envforge.managed=true` (a future `doctor` can do it).
