# Related tools

envforge combines things that other tools do separately. If one of them covers what you need, use it: most are more mature. This page says what each does, and where envforge differs. It was written in December 2026; check each project for its current state.

## The closest: environments for testing distributed systems

| Tool | What it is | Compared with envforge |
|------|-----------|------------------------|
| [Kurtosis](https://github.com/kurtosis-tech/kurtosis) | Builds ephemeral, parameterized multi-service environments ("enclaves") on Docker or Kubernetes, described in Starlark packages. Widely used for multi-client Ethereum testnets. | The closest in spirit, and more powerful as a programmable environment definition. It runs on one Docker host or a Kubernetes cluster. envforge uses plain YAML, includes monitoring, chaos and experiments, and spreads one environment over a laptop and Raspberry Pis over plain SSH, with no cluster. |
| [Testground](https://github.com/testground/testground) | Protocol Labs' platform for testing p2p systems (IPFS, libp2p, Filecoin) at scale, from 2 to thousands of instances, with link shaping through a sidecar. | Built for large test plans written against its SDK. Its public roadmap dates from 2022. envforge runs ordinary images and code unchanged, at small scale, for exploration. |

## Running several containers

| Tool | Compared with envforge |
|------|------------------------|
| [Docker Compose](https://docs.docker.com/compose/) | The standard for multi-container apps on one host, and envforge's spec looks familiar on purpose. Compose has no dependency-aware health waits across hosts, no built-in monitoring, chaos or experiments, and no multi-host mode. |
| Docker Swarm, [Nomad](https://www.nomadproject.io/), [k3s](https://k3s.io/) | Real orchestrators that run well on Raspberry Pis. They schedule and keep services running in production. envforge is for short-lived lab environments you build, break and throw away, and it needs only Docker and SSH on each machine. |
| [Testcontainers](https://testcontainers.com/) | Starts containers from unit and integration tests, in Java, Go, Python and more. It's the right tool for tests in CI. envforge is interactive and long-lived, with dashboards. |
| [Tilt](https://tilt.dev/), [Skaffold](https://skaffold.dev/), [Garden](https://garden.io/) | Inner-loop development on Kubernetes: rebuild and redeploy on save. They target Kubernetes; envforge targets plain Docker. |

## Network emulation labs

| Tool | Compared with envforge |
|------|------------------------|
| [Containerlab](https://containerlab.dev/) | Declarative YAML topologies of network-OS containers (SR Linux, Arista, SONiC, FRR) with explicit point-to-point links. It's for routing and network engineering. envforge works at the application level: services on a flat network, found by name. |
| [Kathará](https://github.com/KatharaFramework/Kathara), Mininet / Containernet | Network scenarios with L2 LANs between devices, used in teaching networking. Same difference: they emulate the network, envforge runs distributed applications on it. |

## Chaos engineering

| Tool | Compared with envforge |
|------|------------------------|
| [Pumba](https://github.com/alexei-led/pumba) | Chaos for Docker containers: kill, pause, stop, `tc netem` delay, loss and corruption, and stress. It is the most similar to `envforge chaos`, but it's a standalone tool. Its netem faults need `tc` in the kernel, which Docker Desktop's WSL2 kernel lacks. envforge uses a TCP proxy and iptables instead, ties faults to an environment's nodes, shows them on the dashboards, and reverts them on its own. |
| [Toxiproxy](https://github.com/Shopify/toxiproxy) | A TCP proxy that injects latency, timeouts and bandwidth limits, configured from tests. `envforge chaos latency` uses the same idea, but transparently, with no change to how services connect. |
| [Blockade](https://github.com/worstcase/blockade) | Partitions, slow and flaky networks for Docker-based distributed systems: the classic tool for this. It has been unmaintained for years, and its forks are archived. |
| [Chaos Mesh](https://chaos-mesh.org/), [LitmusChaos](https://litmuschaos.io/) | Rich chaos platforms for Kubernetes. |
| [Chaos Toolkit](https://chaostoolkit.org/) | Experiments as files: a steady-state hypothesis checked before and after "method" actions, with drivers for many platforms. `envforge experiment` follows the same model, narrowed to envforge's faults and Prometheus checks, plus checks *during* the fault. |

## Correctness testing

[Jepsen](https://jepsen.io/) tests the safety of distributed databases under partitions and clock skew, with linearizability checking. Its companion [Maelstrom](https://github.com/jepsen-io/maelstrom) is a workbench for learning to write distributed algorithms against a simulated network. Both go much deeper into correctness than envforge, which observes behaviour through metrics rather than checking histories.

## Where envforge fits

It puts in **one binary** what a learner would otherwise assemble from Compose, Prometheus and Grafana, Pumba or Toxiproxy, Chaos Toolkit, and SSH scripts:

- a declarative multi-node environment, including your own code built from a folder or git;
- monitoring with history that outlives the environment;
- faults and experiments on top;
- one environment spanning a laptop and Raspberry Pis, with nodes finding each other by name;
- a web UI.

It favours being understandable and safe to experiment with over scale and features. It is not a production tool.
