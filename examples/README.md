# Examples

| Example | Scenario |
|---|---|
| [hello-dns](hello-dns/envforge.yaml) | Two nodes reaching each other by name |
| [hello-deps](hello-deps/envforge.yaml) | Postgres with a health check, init script (bind mount), persistent volume and `${PG_PASSWORD}`; the client starts once the DB is healthy |
| [catalog-tour](catalog-tour/envforge.yaml) | kafka + producer + consumer, postgres, redis, nginx from the catalog |
| [build-demo](build-demo/envforge.yaml) | Nodes built from a local folder (Python API) and from a public GitHub repo, behind an nginx reverse proxy |
| [etl-pipeline](etl-pipeline/README.md) | Near-real-time ETL: two Python sources → Kafka → windowed aggregation → Postgres, all built from local folders, with experiments (consumer lag, at-least-once) |

All examples are runnable and checked against the [schema](../schema/envforge.schema.json) by the tests. The target ETL spec with planned features lives in [docs/vision](../docs/vision/etl-pipeline.yaml).
