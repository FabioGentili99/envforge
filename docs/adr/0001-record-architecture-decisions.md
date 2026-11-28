# 0001. Record architecture decisions

- **Status**: Accepted
- **Date**: 2026-11-28

## Context

envforge is a learning project meant to be published. Its design choices need to stay understandable for future contributors and for the author.

## Decision

Record every significant decision as an ADR in `docs/adr/`, numbered sequentially, using [`0000-template.md`](0000-template.md).
ADRs are never deleted. A changed decision gets a new ADR, and the old one is marked `Superseded by NNNN`.

## Consequences

The history of the design stays in the repository. A pull request that changes the architecture must add or update an ADR.
