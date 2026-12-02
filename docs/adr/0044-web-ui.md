# 0044. Web UI: an embedded single-page app, read-only first

- **Status**: Accepted
- **Date**: 2026-12-02

## Context

Phase 5 includes a web UI. Open question OQ2 asked which stack to use. The options were server-rendered HTML with a little JavaScript, or a single-page app. The UI must:

- show what the CLI shows (environments, node state, logs, alerts, faults, snapshots) in one place;
- update live;
- draw the topology, including nodes on remote hosts ([ADR-0039](0039-multi-host-environments.md)).

envforge is a single binary that users download ([ADR-0018](0018-embed-assets-in-single-binary.md)), so building it must not require Node.js, and the UI must not need a separate server.

## Decision

- **A single-page app**: React and TypeScript, built with Vite, in `web/`. The topology is drawn with React Flow (`@xyflow/react`), which gives pan, zoom and custom nodes. Server-rendered HTML would make an interactive graph and live panels much harder; the interactions are the reason for a UI at all.
- **The built app is committed** in `internal/ui/dist` and embedded with `go:embed`. `go build` keeps working without Node.js, and only people changing the UI need it (`make ui`). A CI job rebuilds it with `npm ci` and fails if the committed bundle differs, as for the dashboards ([ADR-0033](0033-generated-dashboards.md)). The build is reproducible: dependency versions are exact and locked.
- **`envforge ui`** serves the app and a small JSON API on `127.0.0.1:4173` (`--port`, `--open`):
  - `GET /api/environments`: the list, merging the state database with live containers;
  - `GET /api/environments/{env}`: one environment's detail (nodes with their dependencies, host and fault; alerts; faults; snapshots; history; Grafana links);
  - `GET /api/environments/{env}/events`: the same detail as server-sent events, sent when it changes (checked every 2s);
  - `GET /api/environments/{env}/logs?node=`: log lines as server-sent events, from the last 200.

  The API reuses the CLI's packages (executor, chaos, monitor, snapshot, state). Remote hosts are connected on demand over ssh, as for the CLI ([ADR-0037](0037-remote-hosts.md)), and kept open while the UI runs.
- **Server-sent events, not WebSockets**: the data flows one way, the browser reconnects on its own, and the standard library is enough.
- **Localhost only**: it listens on 127.0.0.1 and rejects requests whose `Host` header isn't localhost. Otherwise a web page elsewhere could read the API through DNS rebinding. The API has no authentication, so it must never be exposed.
- **Read-only first** (actions came next, in [ADR-0045](0045-ui-actions.md)): the first version only looks. Changes (up/down, chaos, editing the spec) stay in the CLI and come to the UI in a later step. Actions need confirmations, progress and error reporting; doing them later keeps this step small and safe.
- **Topology layout**: columns are start waves (a node is one column right of its deepest dependency, the order `up` starts them in), and there is one lane per host. An arrow points from a dependency to the nodes that wait for it. Arrows between hosts are dashed ("via host IP"), and arrows that skip columns arc above the nodes in between. A fault is shown with a ⚡ on its node.

## Consequences

- Tested against Docker Desktop with:
  - the microservices example (a latency fault on `users`);
  - the ETL example (7 nodes; a snapshot);
  - the two-host `edge` test environment (a fault on a node of the stand-in host, and logs streamed from both daemons).
  
  The pages were checked in headless Chrome, in both light and dark themes.
- The JavaScript bundle is 112 KB gzipped (React and React Flow), and the binary grows by about 0.4 MB.
- The repository holds generated files (`internal/ui/dist`). The CI check keeps them honest, but they show up in diffs when the UI changes.
- Go's nil slices encode as JSON `null`. The API returns empty lists instead, and the client also guards against `null`: a `null` in one panel blanked the whole page during development.
- Live updates poll Docker every 2s per open page. That is fine for one user on localhost, which is the only intended use.
- Decides OQ2.
