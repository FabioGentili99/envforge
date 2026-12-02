# envforge web UI

The single-page app behind `envforge ui` ([ADR-0044](../docs/adr/0044-web-ui.md)): React + TypeScript, built with Vite.
The topology uses [React Flow](https://reactflow.dev).

You don't need Node.js to build or use envforge: the built app is committed in
[`internal/ui/dist`](../internal/ui/dist) and embedded in the binary. You only need Node.js 20+ to change the UI.

## Develop

```sh
envforge ui                 # terminal 1: the API on http://localhost:4173
cd web && npm ci
npm run dev                 # terminal 2: the app with hot reload; /api is forwarded to envforge ui
```

## Build

```sh
make ui                     # = cd web && npm ci && npm run build → internal/ui/dist
go build ./cmd/envforge     # embeds the new build
```

Commit `internal/ui/dist` together with your changes to `web/`. CI rebuilds the app and fails if it differs.

## Layout

| File | What |
|------|------|
| `src/api.ts` | API types (mirroring `internal/ui/server.go`), fetch and server-sent event helpers |
| `src/App.tsx` | Top bar and hash routing (`#/env/<name>`) |
| `src/components/EnvList.tsx` | Environment cards |
| `src/components/EnvPage.tsx` | One environment: topology, node details, alerts, chaos, snapshots, history |
| `src/components/Topology.tsx` | The graph: start-wave columns, one lane per host, dependency arrows |
| `src/components/Logs.tsx` | Live logs with a regex filter |
| `src/components/Jobs.tsx` | Actions running or done: live output, cancel ([ADR-0045](../docs/adr/0045-ui-actions.md)) |
| `src/components/ChaosForm.tsx` | The chaos form of the node panel |
| `src/components/SpecEditor.tsx` | Spec editor, validated by the server as you type |
| `src/components/Confirm.tsx` | Confirmation dialog showing the equivalent command |
| `src/styles.css` | Styles, light and dark themes |
