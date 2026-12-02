# Snapshots

An environment's data lives in its **named volumes** (Postgres tables, Kafka logs, Redis files). They survive `envforge down` and are deleted only by `down --volumes`. A snapshot copies them all, on every host, so you can come back later: before rerunning an experiment, or after preparing test data.

```sh
envforge snapshot save --env etl clean-data        # copy every named volume
envforge snapshot list --env etl
envforge down --env etl
envforge snapshot restore --env etl clean-data     # put the data back
envforge up -f envforge.yaml                       # starts on the restored data
envforge snapshot delete --env etl clean-data
```

## Clean or live

- **After `down`** (recommended): the snapshot is **clean**. Databases were shut down properly, and it's small and fast. For example, Kafka trims its preallocated index files on a graceful shutdown.
- **While running**: envforge pauses every node for the duration of the copy, so all volumes are captured at the same instant. The result is **crash-consistent**, like a power cut: databases recover from it on start, as after a crash. It can be much slower and larger (Kafka's sparse index files are read in full), and `save` prints a tip about this.

`list` shows which kind each snapshot is.

## Restore

`restore` requires the environment to be **down**. It verifies each archive's checksum, recreates each volume empty (so files created after the snapshot don't survive), and writes the data back with its original owners. There is no undo, so take a snapshot of the current state first if it matters.

## What a snapshot contains

`~/.envforge/snapshots/<env>/<name>/` holds a `manifest.json` (volumes, hosts, sizes, sha256 checksums) and one `.tar.gz` per volume, plus a copy of the spec when envforge knows where it is. Snapshots hold **data, not images**: restoring after changing your code restores the old data with the new code. [ADR-0043](../adr/0043-snapshots.md) has the design.
