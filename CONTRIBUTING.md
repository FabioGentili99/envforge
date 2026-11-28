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
| `platform/` | Configs of the monitoring/registry stack |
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
