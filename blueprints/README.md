# Blueprints

Starter projects for `envforge init` ([ADR-0042](../docs/adr/0042-blueprints.md)):

```sh
envforge blueprint list
envforge init microservices myshop --name myshop    # copies the project into ./myshop
cd myshop && envforge up
```

| Blueprint | From |
|---|---|
| `etl-pipeline` | [examples/etl-pipeline](../examples/etl-pipeline/README.md) |
| `microservices` | [examples/microservices](../examples/microservices/README.md) |
| `web-app` | [examples/web-app](../examples/web-app/envforge.yaml) |

A blueprint *is* a runnable example: [blueprints.yaml](blueprints.yaml) only names it and describes it.
To add one, make the example work under `examples/`, then list it here.
