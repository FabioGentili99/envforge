# 0043. Snapshots: volumes copied through the Docker archive API

- **Status**: Accepted
- **Date**: 2026-11-29

## Context

Phase 5 includes snapshots: save the state of an environment and return to it later, e.g. before rerunning an experiment or after preparing test data. An environment's state lives in its named volumes, which already survive `down` ([ADR-0023](0023-volume-lifecycle.md)). Volumes can sit on remote hosts ([ADR-0039](0039-multi-host-environments.md)), reached only through the Docker API over ssh.

## Decision

- **What**: a snapshot is a copy of every named volume of the environment, on every host, plus a copy of the spec, stored in `<ENVFORGE_HOME>/snapshots/<env>/<name>/`: a `manifest.json` (volumes, hosts, sizes, sha256 checksums, spec hash, paused nodes) and one `<host>__<volume>.tar.gz` per volume.
- **How**: through the Docker API's archive endpoints (`docker cp`). envforge creates, but never starts, a helper container with the volume mounted on `/data`, then streams the volume out (`CopyFromContainer`) or back in (`CopyToContainer` with `CopyUIDGID`, so file owners are kept, which Postgres requires). No tools are needed in any image, and the same code works over the ssh transport to a Pi. Compression happens on the machine running envforge (gzip, `BestSpeed`).
- **Consistency**: `save` works on a running environment by pausing all its nodes for the duration of the copy (`docker pause`). That gives a crash-consistent snapshot, like a power cut. All volumes are captured at the same instant, so, for example, Kafka offsets and Postgres rows agree. Databases recover from it by design. `save` on an environment that is down gives a clean snapshot. `list` shows which kind each snapshot is.
- **Restore** requires the environment to be down. It verifies each archive's checksum, replaces each volume (removed and recreated empty, so files deleted since the snapshot don't survive), and writes the archive back. `envforge up` then starts on the restored data, reusing the volumes.
- `envforge snapshot save|restore|list|delete`. Saves and restores are recorded in `history`.

## Consequences

- Tested with the ETL example. A live snapshot was restored after more data had arrived: the stored orders went back from 422 to 215, and Postgres logged its automatic crash recovery from the copy. A clean snapshot restored without any recovery.
- **The archive API isn't sparse-aware.** Kafka preallocates 10 MB index files per segment as sparse files: 1.2 GB apparent, 1 MB on disk in the ETL example. A live snapshot reads the full apparent size (16s with `BestSpeed`, 24s with default gzip), and a restore of it writes the zeros back as real data. On a graceful shutdown Kafka trims its indexes, so **a snapshot taken after `down` is consistent, small and fast**: Kafka's volume took 0.1s (74 KiB) instead of 14.5s, and restored in 0.2s instead of 39s. `save` prints this tip whenever it pauses nodes.
- Snapshots hold data, not images: restoring a spec whose built images changed restores the old data with the new code.
- A restore replaces volumes in place; there is no "undo". Take a snapshot first if the current data matters.
