# Examples

| Example | Scenario |
|---|---|
| [hello-dns](hello-dns/envforge.yaml) | Two nodes reaching each other by name |
| [hello-deps](hello-deps/envforge.yaml) | Postgres with a health check, init script (bind mount), persistent volume and `${PG_PASSWORD}`; the client starts once the DB is healthy |
| [catalog-tour](catalog-tour/envforge.yaml) | kafka + producer + consumer, postgres, redis, nginx from the catalog |
| [build-demo](build-demo/envforge.yaml) | Nodes built from a local folder (Python API) and from a public GitHub repo, behind an nginx reverse proxy |
| [web-app](web-app/envforge.yaml) | nginx serving a page and proxying to a Python app (standard library only), Redis behind it; blueprint `web-app` |
| [microservices](microservices/README.md) | Services calling each other by name behind a gateway, open-workload traffic, hand-written metrics, a latency experiment; blueprint `microservices` |
| [etl-pipeline](etl-pipeline/README.md) | Near-real-time ETL: two Python sources → Kafka → windowed aggregation → Postgres, all built from local folders, with experiments (consumer lag, at-least-once) |

All examples are runnable and checked against the [schema](../schema/envforge.schema.json) by the tests. The target ETL spec with planned features lives in [docs/vision](../docs/vision/etl-pipeline.yaml).
