# Contributing to envforge

Thanks for your interest! envforge is a learning-oriented project, and contributions of any size are welcome.

## Development setup

Requirements: Go (see `go.mod`), Docker, `make`, and optionally [golangci-lint](https://golangci-lint.run).

```sh
git clone https://github.com/FabioGentili99/envforge.git
cd envforge
make build     # -> bin/envforge
make test
make lint
```

On Windows, run `make` from Git Bash or WSL.

## Repository layout

| Path | Contents |
|---|---|
| `cmd/envforge/` | CLI entrypoint (kept tiny) |
| `internal/` | Implementation, one package per component (see `docs/architecture.md`) |
| `catalog/` | Built-in service templates, one folder per service |
| `blueprints/` | Built-in environment templates |
| `platform/` | Configs of the monitoring stack (an envforge spec, embedded in the binary) |
| `tools/` | Development tools, e.g. the Grafana dashboard generator |
| `schema/` | JSON Schema of `envforge.yaml` |
| `examples/` | Example environments |
| `docs/` | Architecture, roadmap and ADRs |

## Workflow

1. Open an issue first for anything non-trivial.
2. Branch from `main`: `feat/<topic>`, `fix/<topic>`, `docs/<topic>`.
3. Use [Conventional Commits](https://www.conventionalcommits.org): `feat(catalog): add redis template`.
4. Add tests (use `internal/dockertest` to fake Docker), update docs and `CHANGELOG.md` (*Unreleased* section).
5. If you change the architecture, add an ADR in `docs/adr/` (copy `0000-template.md`).

## Adding a catalog service

Create `catalog/<service>/` following [`catalog/README.md`](catalog/README.md). Images must be multi-arch (amd64 + arm64).
If the service has a Prometheus exporter, declare it as `exporter:` and consider adding a dashboard.

## Changing the platform

- **Dashboards** are generated: edit `tools/grafana/dashboards.py`, run `make dashboards` (Python 3.9+) and commit
  the regenerated JSON too. CI fails if they differ ([ADR-0033](docs/adr/0033-generated-dashboards.md)).
- **Alert rules** live in `platform/prometheus/rules/`; add a promtool test case for every rule, including the
  situations that must not fire, and run `make test-rules` (needs Docker).
- Platform files are embedded in the binary: rebuild envforge before `envforge platform up` to try a change.
