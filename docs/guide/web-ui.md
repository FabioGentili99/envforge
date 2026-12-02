# The web UI

```sh
envforge ui --open          # http://localhost:4173, until Ctrl+C
envforge ui --port 8090     # another port
envforge ui --read-only     # look, don't touch
```

The UI is part of the binary and listens only on `localhost`.

## Environments

![The environment list](../images/web-ui-environments.png)

The start page lists every environment with its state, how many nodes run (and where), and how many alerts fire. The platform and host agents are listed separately.

## An environment's page

- **Topology**: one box per node. Columns follow the start order, and there is one lane per host. Arrows point from a dependency to the nodes that wait for it; dashed arrows cross hosts. The colour shows the state: green running, amber starting, red stopped or unhealthy, purple with a ⚡ when a chaos fault is active. Pan and zoom with the mouse.
- **Node details**: click a node to see its host, image, status, ports and dependencies, and to switch the logs to that node.
- **Logs**: live, from every node or the selected one, with a filter (regular expressions work) and a pause button.
- **Alerts, chaos faults, snapshots, history**, and links to the environment's Grafana dashboard and alerts.

Everything updates by itself every few seconds.

![An environment's page: topology, node details, chaos, experiments](../images/web-ui-topology.png)

## Actions

The toolbar starts and stops the environment: **▶ Up**, **↻ Restart** (down, then up), **■ Down**, and **Down + delete data**, which asks you to type the environment's name. The node panel injects **chaos** and **heals** a node, the Chaos panel has **Heal all**, and the Experiments panel runs the experiments found in the spec's `experiments/` folder.

![Confirming a chaos fault, with the equivalent command](../images/web-ui-chaos.png)

Every action asks for confirmation (except up and heal) and shows the **equivalent command**, e.g. `envforge chaos latency --env shop -d 2m users 200ms`. Actions run envforge's own commands in the background, so they do exactly what the CLI does. Their output streams into a console on the page, and **cancel** works like Ctrl+C: an experiment still heals its faults, and `up` rolls back. One action runs at a time per environment.

The UI can act on environments that have been started once with `envforge up`, since that records where their spec is. The platform and host agents are managed with `envforge platform` and `envforge host`.

## Spec editor

The **Spec** tab edits `envforge.yaml` in place. The content is validated as you type, exactly as `envforge validate` would: unknown fields, port clashes, catalog parameters, host placement. Errors point at their line. Only a valid spec can be saved (Ctrl+S), and **Save & restart** applies the change. Renaming the environment isn't allowed here, because that would make a new one.

For bigger edits, your editor with the JSON schema gives completion as well ([Install](install.md#editor-support)).

## Security

The UI has no login, so it must never be reachable from other machines:

- It binds to `127.0.0.1` and rejects requests addressed to any other host name (DNS rebinding).
- Changing requests must carry a header that other websites can't add (cross-site request forgery).
- The browser never sends command lines, only intentions ("latency on users, 200ms"). The server builds the command and checks every value.

To show the UI to someone else, share your screen, not the port. [ADR-0044](../adr/0044-web-ui.md) and [ADR-0045](../adr/0045-ui-actions.md) have the details.
