# Examples

| Example | Scenario |
|---|---|
| [hello-dns](hello-dns/envforge.yaml) | Two nodes reaching each other by name |
| [hello-deps](hello-deps/envforge.yaml) | Postgres with a health check; the client starts only once it is healthy. Ports, logs, exec |
| [etl-pipeline](etl-pipeline/envforge.yaml) | Near-real-time ETL: 2 sources → Kafka → processor → Postgres (target spec, not runnable yet) |

> The spec format is a draft until Phase 1 is complete.
