# 0046. Releases: GoReleaser on a tag, draft first

- **Status**: Accepted
- **Date**: 2026-12-02

## Context

Phase 6 publishes envforge. Users should download one binary for their system, verify it, and know what changed, without installing Go. envforge is a single static binary: the SQLite driver is pure Go, and every asset is embedded ([ADR-0018](0018-embed-assets-in-single-binary.md)). So cross-compiling is straightforward. What needs deciding is which platforms, how versions are stamped, and how a release is made safely.

## Decision

- **GoReleaser** builds the release (`.goreleaser.yaml`), with `CGO_ENABLED=0`, `-trimpath` and the commit time as file timestamp, so builds are reproducible. The version, commit and date are stamped into `internal/version`.
- **Platforms**:
  - Windows, Linux and macOS, each on amd64 and arm64;
  - **no 32-bit ARM**, because Raspberry Pis need a 64-bit OS ([ADR-0016](0016-raspberry-pi-3b-constraints.md));
  - macOS is built but untested, and the guide says so.
- **Archives**: `zip` for Windows, `tar.gz` elsewhere, with LICENSE, README and CHANGELOG, plus a `checksums.txt` (SHA-256).
- **Trigger**: pushing a `v*` tag runs `.github/workflows/release.yml`. It runs the tests, takes the release notes from the version's section of `CHANGELOG.md` (`scripts/release-notes.sh`, which fails when the section is missing), and runs GoReleaser.
- **Draft first**: the release is created as a draft. A person reviews the notes and files, then publishes. Tags with a suffix (`v1.1.0-rc.1`) become pre-releases.
- **Version numbers** follow Semantic Versioning, starting at 1.0.0. The CLI commands and flags, the `envforge/v1` spec and experiment formats, and the hosts file are the public interface.
- `make release-snapshot` runs the same build locally in GoReleaser's Docker image, without publishing.
- Not in 1.0: package managers (Homebrew, Scoop, winget), signed binaries, SBOMs. They can come later without changing the archives.

## Consequences

- Tested locally with GoReleaser v2.20.3 in Docker:
  - a snapshot build produced every archive and its checksums;
  - the Linux binaries ran on amd64, and on arm64 and armv7 under emulation;
  - a tagged build in a throwaway clone stamped `envforge 1.0.0 (commit 59dbd6a, built …)`. Untagged snapshot builds show `commit none`, which is GoReleaser's behaviour without tags.

  armv7 was dropped afterwards, as decided above.
- The release workflow itself can only run on GitHub. The first tag is its real test, and the draft step makes that safe.
- A release needs its CHANGELOG section written before tagging. This is intended.
