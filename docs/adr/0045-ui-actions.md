# 0045. Web UI actions: envforge's own commands, run as jobs

- **Status**: Accepted
- **Date**: 2026-12-02

## Context

The first web UI only shows things ([ADR-0044](0044-web-ui.md)). Phase 5 also asks it to change them: start and stop environments, inject and heal faults, run experiments, and edit the spec. The CLI already does all of this, with behaviour that has been tested for real: graceful shutdown in dependency order, rollback on a failed `up`, self-reverting faults, and experiments that heal even when interrupted.

Letting a web page change things raises two questions: how the page asks for a change, and who is allowed to ask.

## Decision

- **Actions run envforge's own commands, in-process.** `envforge ui` gives the server a runner that builds a fresh cobra command tree and runs it with the given arguments, its output captured. A UI action therefore does exactly what the same command line does, including its output, its rollback and its history records. There is no second implementation that could drift from the CLI. Each confirmation dialog shows the equivalent command, so the UI also teaches the CLI.
- **The page sends intentions, not command lines.** `POST /api/environments/{env}/actions` takes `{"action": "chaos", "kind": "latency", "node": "users", "value": "200ms", "duration": "2m"}`, and the server builds the arguments itself.
  - Every value is checked: nodes must belong to the environment, durations, percentages and memory sizes must parse, and an experiment must be one of the files listed in the spec's `experiments/` folder.
  - Positional arguments come after `--`, so a value can never be read as a flag.
  - The actions are `up`, `down` (optionally `--volumes`), `restart` (down, then up: `up` refuses an environment that exists), `chaos` (latency, loss, partition, pause, kill, stress, restart), `heal`, and `experiment`.
- **Jobs.** An action runs in the background as a job. `GET /api/jobs/{id}/output` streams its output (server-sent events), and `POST /api/jobs/{id}/cancel` cancels it like Ctrl+C on the command: an experiment still heals its faults, and `up` rolls back. Only one job can run per environment at a time; a second gets 409, because, for example, an `up` during a `down` would race. Jobs live in memory, and the last 50 are kept.
- **Spec editing.**
  - `GET /api/environments/{env}/spec` returns the file and its experiments.
  - `POST …/spec/check` validates unsaved content exactly as `envforge validate` would. That covers variables from `.env`, catalog expansion and host placement. It uses a new `spec.LoadData`, which treats the content as if it were saved at the spec's path.
  - `PUT …/spec` saves, but only if the content is valid and keeps the environment's name (a new name would be a new environment). The file is replaced atomically.
  - The page checks the content while you type and marks the error line. "Save & restart" applies the change.
- **Who may ask.** The server still listens only on localhost and checks the `Host` header ([ADR-0044](0044-web-ui.md)). Changes add a defence against cross-site request forgery: a page on another site can send a POST to `localhost`, but it can't add a custom header without a CORS preflight, which this server never approves. Every changing request must therefore:
  - carry `X-Envforge: 1`;
  - if `Sec-Fetch-Site` is present, have it be `same-origin` (or `none`);
  - if `Origin` is present, have it be localhost.
- **Limits.**
  - The platform and host agents stay with `envforge platform` and `envforge host`.
  - An environment must have been started once with `envforge up`, which records where its spec is.
  - `envforge ui --read-only` turns every action off.
- **Confirmations.** Every action asks first, except `up` and `heal`. Deleting volumes asks you to type the environment's name.

## Consequences

- Tested against Docker Desktop on a copy of the microservices blueprint:
  - injected latency, saw the ⚡ appear, healed it;
  - got a 409 for a second action during a running one;
  - had a misspelt field (`portz`) and a port clash rejected, with the error line marked;
  - saved a port change and applied it (the gateway answered on the new port);
  - ran the `users-latency` experiment (PASSED in 1m31s);
  - cancelled an experiment during its fault (the fault was reverted);
  - deleted the environment and its volumes.

  These steps were driven through the API and through clicks in headless Chrome.
- The cobra command tree is built for every action. The CLI keeps no global state, so this is safe and cheap.
- The editor is a plain text area with line numbers: no syntax highlighting or completion, but no 150 KB editor bundle either. The JSON schema ([ADR-0026](0026-hand-written-json-schema.md)) still gives editors like VS Code full completion.
- Jobs are lost when `envforge ui` stops. Their effects are not, and `history` still records them.
