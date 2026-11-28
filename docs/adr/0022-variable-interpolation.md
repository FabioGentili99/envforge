# 0022. Variable interpolation in envforge.yaml

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

Specs need values that shouldn't be committed (passwords) or that change between machines (image tags, IPs). Specs also contain shell snippets in `command:` that use `$VAR` and `$(...)` themselves.

## Decision

- Syntax: `${VAR}` (error if unset), `${VAR:-default}` (default if unset or empty), and `$${` for a literal `${`.
- **Bare `$VAR` and `$(...)` are not interpolated**, so shell snippets work as written. This deliberately differs from Docker Compose, which interpolates `$VAR` and forces `$$VAR` in scripts.
- Sources, by priority: the process environment, then a `.env` file next to the spec (the same order as Compose).
- Substitution runs **after** YAML parsing, on string values only. A value containing `: ` or `#` can't break the YAML structure. Errors name the exact location (`nodes[0].env.A: variable MISSING is not set`) and are all reported at once.
- `.env` is git-ignored. Examples ship a `.env.example`.

## Consequences

- Non-string fields (e.g. `cpus`) can't use variables. That's acceptable for now.
- Fewer surprises for shell users, at the cost of a small difference from Compose.
