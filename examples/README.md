# Examples

| Example | Scenario |
|---|---|
| [hello-dns](hello-dns/envforge.yaml) | Two nodes reaching each other by name |
| [hello-deps](hello-deps/envforge.yaml) | Postgres with a health check, init script (bind mount), persistent volume and `${PG_PASSWORD}`; the client starts once the DB is healthy |
| [catalog-tour](catalog-tour/envforge.yaml) | kafka + producer + consumer, postgres, redis, nginx from the catalog |
| [build-demo](build-demo/envforge.yaml) | Nodes built from a local folder (Python API) and from a public GitHub repo, behind an nginx reverse proxy |
| [etl-pipeline](etl-pipeline/envforge.yaml) | Near-real-time ETL: 2 sources → Kafka → processor → Postgres (target spec, not runnable yet) |

> The spec format is a draft until Phase 1 is complete.
