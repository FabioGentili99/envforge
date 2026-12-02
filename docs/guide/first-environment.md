# Your first environment

This walk-through uses the **microservices** blueprint: a gateway (nginx), two Python services and a traffic generator. Its nodes are limited to 256 MiB of memory in total, and it needs no other setup.

## 1. Create a project

```sh
envforge blueprint list                  # etl-pipeline, microservices, web-app
envforge init microservices myshop       # copies a runnable project into ./myshop (environment "shop")
cd myshop
```

The environment keeps the blueprint's name, `shop`; `--name` picks another. The folder holds the spec (`envforge.yaml`), the services' code (`services/`), the gateway's configuration, a README explaining what to try, and an `experiments/` folder.

## 2. Look before you leap

```sh
envforge validate      # errors in the spec, all reported at once
envforge plan          # what `up` would do: images to pull or build, start order (waves), ports
```

`plan` shows the **waves**: nodes whose dependencies are ready start together. Here `users` starts first, then `orders`, then the `gateway`, then `traffic`.

## 3. Start it

```sh
envforge up
```

`up` builds the images of nodes with a `build:` section, pulls the others, creates a private network, and starts the nodes wave by wave. Each node waits until its dependencies are **ready**: healthy if they have a health check, otherwise running. If anything fails, everything created so far is removed (`--keep-on-failure` keeps it for debugging).

```sh
envforge status                  # state, health, published ports of each node
curl http://localhost:8081/api/orders
```

## 4. Look inside

```sh
envforge logs --follow                # every node, interleaved and prefixed
envforge logs orders --tail 20        # one node
envforge exec users                   # a shell inside a node
envforge exec users ps aux            # or a single command
```

Commands find the environment from `./envforge.yaml`. From elsewhere, pass `-f path/to/envforge.yaml`, or `--env shop` for commands that only need the name.

## 5. Watch and break it

Start the monitoring platform once. It watches every environment, including those started earlier:

```sh
envforge platform up             # Grafana on http://localhost:3000
envforge ui --open               # or the web UI: topology, logs, actions
```

Then slow down a dependency, and watch the dashboards:

```sh
envforge chaos latency users 300ms --duration 2m
envforge chaos list
envforge chaos heal                    # or let it expire
```

Or turn it into an experiment with a verdict:

```sh
envforge experiment run experiments/users-latency.yaml
```

See [Observability](observability.md) and [Chaos and experiments](chaos.md).

## 6. Change it

Edit `envforge.yaml`, for example to give `orders` more memory or add a node. Then apply it:

```sh
envforge down && envforge up
```

`up` refuses an environment that already exists, so a change means `down` then `up`. The web UI's spec editor does the same with **Save & restart**. Named volumes, and so your data, survive `down`.

## 7. Clean up

```sh
envforge down                    # stops nodes gracefully, keeps named volumes
envforge down --volumes          # also deletes the data
envforge platform down           # keeps metric and log history (--volumes deletes it)
envforge list                    # anything left?
```

## Next

- The other blueprints: `etl-pipeline` (Kafka, Postgres, Python producers and a processor) and `web-app` (nginx, Python, Redis).
- Write your own spec: [The spec](spec.md).
- The [examples folder](../../examples/README.md) has smaller, focused examples (`hello-dns`, `hello-deps`, `build-demo`, `catalog-tour`).
