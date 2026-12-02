# Troubleshooting

## Start with `doctor`

```sh
envforge doctor              # check Docker and buildx; compare recorded state with what exists
envforge doctor --fix        # adopt untracked environments, remove leftovers, fix stale records
envforge doctor --fix --volumes --images    # also delete kept data and built images of stopped environments
```

`doctor` changes nothing without `--fix`, and deletes data only with the extra flags. `envforge list` shows every environment, live and recorded.

## Common problems

**`up` says the environment already exists.** It is running, or something of it is left over. Run `envforge down` first (that's also how a changed spec is applied), or `envforge doctor --fix` if `down` finds nothing.

**A port is already in use.** Another program, or another environment, publishes the same host port. Change the host side of `ports` (`"8082:80"`), or find the culprit with `envforge list` or `docker ps`. The platform uses 3000, 9090, 3100 and 9093, and the UI uses 4173.

**A node never becomes ready.** `up` stops at the first node that exits or turns unhealthy, prints its last log lines, and removes what it created. To investigate, run `envforge up --keep-on-failure`, then `envforge logs <node>` and `envforge exec <node>`. Then try the health check command yourself inside the node. Slow starters (JVMs on a Pi) may need `healthcheck.startPeriod` or a longer `up --timeout`.

**A node keeps getting killed.** It reaches its memory limit (the MemoryNearLimit alert warns first). Raise `resources.memory`. On Docker Desktop, also check how much memory the VM has: Settings → Resources, or `.wslconfig` on Windows.

**A build fails.** `envforge build <node>` shows the full output. Builds use your `docker` CLI, with BuildKit when `docker buildx` is available.

**`logs` after `down` shows nothing.** History comes from the platform's Loki, which only has what it collected while it was running. Start the platform before the environment.

**An experiment is ABORTED.** Its steady state never held, so nothing was injected. Check the queries in Grafana's Explore view: is the platform running, does the service serve metrics, and does the query return a single number?

**A remote host doesn't answer.** `envforge host check <host>` tries each SSH target and says what failed. Try `ssh user@address docker version` by hand: it must work without a password prompt, and without sudo.

**Remote nodes can't reach a local node (or the other way round).** The node they depend on must publish its port with the same number (`9092:9092`), and the firewall of the machine it runs on must allow it. `validate` checks the first.

## Known limitations

- **Docker Desktop is a VM.** Host metrics describe the VM, per-container disk I/O isn't collected, and `tc netem` isn't available (envforge's network faults don't need it).
- **Latency is TCP-only** and delays a node's responses, not its own requests.
- **Partitions** only work between nodes on the same host.
- **`stress` on cgroup v2 hosts** (most Linux machines and Pis) needs `--neighbor`.
- **`doctor` cleans images on the local host only.**
- **After registering your first remote host**, restart the platform so it accepts connections from the network.
- **A real Raspberry Pi** hasn't been tested yet; the remote-host code is tested against a containerized stand-in.

## Reporting a problem

Please open an issue with:
- the output of `envforge version` and `envforge doctor`;
- the spec (without secrets);
- the command and its full output.
