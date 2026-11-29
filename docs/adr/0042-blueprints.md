# 0042. Blueprints are the runnable examples

- **Status**: Accepted
- **Date**: 2026-11-29

## Context

Phase 5 includes blueprints, starter projects for common scenarios (etl-pipeline, microservices, web-app), so a new user gets a working project in one command. The original placeholder planned parameterized templates (`envforge blueprint new <name> --param key=value`). Templates are a second copy of every scenario, with a template language on top, and nothing guarantees they still work.

## Decision

- **A blueprint is a runnable example.** [`blueprints/blueprints.yaml`](../../blueprints/blueprints.yaml) only names an example folder and describes it. The examples are embedded in the binary (`//go:embed all:examples`, so `.env.example` and `.dockerignore` are included), and `envforge init <blueprint> [dir] [--name env]` copies one. What a user starts from is exactly what CI validates and what was run during development.
- **Adapted on copy**, without a template language. `examples/<name>/` paths in comments and READMEs are dropped, so commands read `envforge up`. The editor-schema modeline points to the published schema URL instead of `../../schema`. With `--name`, the spec's `name:`, `--env <name>` flags and container names (`<env>-<node>`) are renamed everywhere. `__pycache__` and `.env` files are not copied.
- **Safe by default**: `init` refuses a non-empty folder unless `--force`. `envforge blueprint list` shows what's available.
- **Two new examples** complete the roadmap's set: [web-app](../../examples/web-app/envforge.yaml) (nginx, a Python app, Redis) and [microservices](../../examples/microservices/README.md) (a gateway, `users` and `orders` calling each other, open-workload traffic and an experiment). Their services use only the Python standard library, including a minimal Redis client and hand-written Prometheus metrics, so images build in seconds and the internals are readable.

## Consequences

- Blueprints can't drift from what works: a test initialises every blueprint into a temporary folder, with a new name, and validates the result.
- There are no parameters beyond the name. Customising a blueprint means editing the copied files, which is the point of a starter project.
- The binary grows by the examples' size (source files, a few hundred KB).
- Running the new examples taught two lessons, now in the microservices README. A **closed-loop load generator hides slowdowns**: the first run of the latency experiment failed because the generator slowed down with the system, and it now uses an open workload. A **socket timeout doesn't cover DNS**: with `users` killed, orders failed after 2.5s rather than the 1s timeout, because the stopped container's name had vanished from Docker's DNS.
