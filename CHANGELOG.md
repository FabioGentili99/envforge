# Changelog

All notable changes to this project are documented in this file.
The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- Project structure, architecture document and ADRs 0001 to 0018.
- Phase 0: `envforge validate`, `up`, `down`, `status`, `version` commands (cobra CLI).
- `envforge.yaml` v1 draft: `name`, `nodes[].name/image/command/env/resources` with strict parsing,
  validation that reports every error at once, and Kubernetes-style memory units.
- Single-host executor: per-environment bridge network with DNS by node name, CPU/memory limits,
  `envforge.*` labels, image pull on demand, automatic rollback on failure (`--keep-on-failure` to disable).
- `examples/hello-dns`.
