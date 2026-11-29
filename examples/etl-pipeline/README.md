# ETL pipeline

A near-real-time data pipeline: two sources publish events to Kafka, a stream processor aggregates
them in 10-second windows and upserts the results into Postgres. Every service except Kafka and
Postgres is built from a folder here, so you can change the code and run `envforge up` again.

```
source-orders  ─┐                       ┌─> warehouse (Postgres: order_stats, sensor_stats)
                ├─> kafka (orders, sensors) ─> processor
source-sensors ─┘
```

| Node | What it is | Code |
|---|---|---|
| `source-orders` | Random e-commerce orders, Poisson arrivals at `ORDERS_RATE`/s (default 5), keyed by customer | [sources/orders](sources/orders/producer.py) |
| `source-sensors` | 8 simulated temperature sensors, `SENSORS_RATE`/s (default 10), with rare spikes | [sources/sensors](sources/sensors/producer.py) |
| `kafka` | Catalog `kafka` (KRaft, single broker), topics with 3 partitions | `envforge catalog show kafka` |
| `processor` | Consumes both topics, aggregates per window, upserts, then commits offsets | [processor](processor/processor.py) |
| `warehouse` | Catalog `postgres`, schema from [init/01-schema.sql](init/01-schema.sql) | `envforge catalog show postgres` |

## Run it

```sh
envforge up -f examples/etl-pipeline/envforge.yaml      # first run builds 3 images (~1 min)
envforge logs -f examples/etl-pipeline/envforge.yaml processor --follow
```

`up` returns once every node is healthy. Kafka and Postgres pass their own checks. A source is
healthy after Kafka acknowledged its first event. The processor is healthy once it is connected to
both Kafka and Postgres.

## Watch it in Grafana

With the platform running (`envforge platform up`), `up` prints the link to the environment's
dashboard: CPU, memory and network per node. The **ETL pipeline** dashboard (envforge menu at the top
right of any envforge dashboard) shows the pipeline itself: events in and out, consumer lag, event latency,
flush duration and the warehouse tables; **Kafka** and **PostgreSQL** show the services. Things to look for:

- **CPU throttled**: the limit is enforced per 100 ms period, so short bursts get throttled even when
  the average is low. Averages hide this; throttling shows it. Try `envforge chaos stress --env etl
  processor --cpu 2`: the processor's cgroup hits its 0.5-core cap, is throttled in every period, and its
  flush time triples. (A true story: Kafka used to be throttled in 20-30% of periods at idle. A stress
  test led to the cause, its health check starting a JVM every 3 seconds; see ADR-0035.)
- **Memory used vs limit**: Kafka sits around 40% of its 1 GiB. Set `memory: 512Mi` to see it
  approach 100% (an OOM kill restarts nothing: the node just exits, and `envforge list` says degraded).
- **Network**: the processor receives what the sources send, and sends far less to the warehouse.
  That's the aggregation at work.
- **Scrape targets**: the sources and the processor serve their own `/metrics` (`metrics:` in the
  spec), and the catalog added `kafka-exporter` and `warehouse-exporter`.

Query them in Grafana's Explore (sign in as admin/admin) or at http://localhost:9090:

| PromQL | What it shows |
|---|---|
| `sum by (node) (rate(etl_events_produced_total{env="etl"}[1m]))` | events per second each source gets acknowledged |
| `sum by (topic) (rate(etl_events_processed_total{env="etl"}[1m]))` | events per second the processor stores |
| `sum by (topic) (kafka_consumergroup_lag{env="etl", consumergroup="processor"})` | events waiting in Kafka (stop the processor and watch it grow) |
| `etl_event_latency_seconds{env="etl"}` | age of the newest event when its batch was stored |
| `histogram_quantile(0.95, sum by (le) (rate(etl_flush_duration_seconds_bucket{env="etl"}[1m])))` | p95 of a database transaction plus offset commit |
| `pg_stat_database_tup_inserted{env="etl", datname="analytics"}` | rows Postgres inserted |

## Look at the data

```sh
envforge exec -f examples/etl-pipeline/envforge.yaml warehouse psql -U etl -d analytics
```

```sql
-- How fresh is the warehouse? since_last_write stays around 1-2 seconds.
SELECT * FROM freshness;

-- Revenue per product, last minute
SELECT product, sum(orders) AS orders, sum(revenue) AS revenue
FROM order_stats WHERE window_start > now() - interval '1 minute'
GROUP BY product ORDER BY revenue DESC;

-- Sensor averages per window; spot the spikes in temp_max
SELECT * FROM sensor_averages ORDER BY window_start DESC, sensor_id LIMIT 16;
```

From your machine: Postgres on `localhost:15432` (user `etl`, password `etl` or `PG_PASSWORD`),
Kafka on `localhost:29092`.

## Experiments

**Consumer lag and catch-up.** Stop the processor, let events pile up in Kafka, start it again:

```sh
docker stop etl-processor
envforge list                     # etl is "degraded", 4/5 nodes
envforge exec -f examples/etl-pipeline/envforge.yaml kafka \
  /opt/kafka/bin/kafka-consumer-groups.sh --bootstrap-server localhost:9092 --describe --group processor
docker start etl-processor        # the LAG column drops to ~0 within seconds
```

Nothing is lost: the processor resumes from its last committed offsets, and the late events land in
the windows they belong to (windows use the event timestamp, not the processing time).

**Check that every event was stored once.** Stop the sources, then compare the warehouse with Kafka:

```sh
docker stop etl-source-orders etl-source-sensors
# CURRENT-OFFSET summed over partitions = number of events processed
envforge exec -f examples/etl-pipeline/envforge.yaml warehouse \
  psql -U etl -d analytics -c "SELECT sum(orders) FROM order_stats" -c "SELECT sum(readings) FROM sensor_stats"
```

**At-least-once in practice.** Offsets are committed after the database transaction. `docker stop`
lets the processor finish cleanly, so the counts match. A crash (`docker kill etl-processor`) usually
loses only the in-memory batch, which is not stored yet, so it is re-read and the counts still match.
But a crash in the short gap *between* the database commit and the offset commit stores that batch
(up to 2 seconds of events) twice. Making this exactly-once means storing the offsets in Postgres in
the same transaction as the aggregates. That's a good exercise.

**Consumer groups and crashes.** On `down`, envforge stops the processor before Kafka, so the
processor can leave its consumer group. A crash can't do that. Kill the processor, recreate the
environment and read what Kafka did, after the fact, from the platform's logs:

```sh
docker kill etl-processor
envforge down -f examples/etl-pipeline/envforge.yaml
envforge up   -f examples/etl-pipeline/envforge.yaml
envforge logs -f examples/etl-pipeline/envforge.yaml kafka | grep "group processor"
```

Kafka keeps the dead member until its session expires. Until then the new processor gets no
partitions ("Preparing to rebalance"), then "has failed, removing it" and "Stabilized". The processor
sets `session.timeout.ms` to 10s, so the wait is about 10 seconds. With the default of 45s, and runs
shorter than that, a processor can sit idle forever.

**Alerts.** With the platform running, stop the processor (`docker stop etl-processor`) and run
`envforge alerts` after a minute: NodeDown fires for it (critical), and a few minutes later
KafkaConsumerLagGrowing (the backlog passes 500 and keeps growing). `envforge list` shows the count.
Start it again (`docker start etl-processor`): both resolve once the processor has caught up.

**Chaos.** Break the pipeline on purpose and watch the dashboards (faults show as red annotations):

| Experiment | What happens |
|---|---|
| `envforge chaos latency --env etl kafka 200ms -d 90s` | the processor's flush p95 jumps from ~80ms to ~240ms (every offset commit waits); throughput doesn't change, the producers send asynchronously |
| `envforge chaos pause --env etl processor -d 15s` | longer than the 10s session timeout: Kafka gives the partitions away. On unpause the offset commit fails; the processor logs that the batch will be processed twice and continues (it used to crash: that's what this experiment found) |
| `envforge chaos kill --env etl processor -d 0` | NodeDown fires within a minute, the lag grows; `envforge chaos heal --env etl` starts it again and it catches up |
| `envforge chaos partition --env etl processor kafka -d 45s` | the processor can still reach Postgres but not Kafka: processing stops, lag builds up (~470 events in 45s); after the partition it reconnects and catches up within seconds |
| `envforge chaos stress --env etl processor --cpu 2 -d 1m` | the processor's 0.5-core limit is shared with 2 busy workers: throttled in 100% of periods, flush p95 48ms → 145ms |
| `envforge chaos stress --env etl kafka --memory 600Mi -d 1m` | Kafka's working set climbs to ~920 of its 1024 MiB and the kernel swaps Kafka's own memory out (~135 MiB). That's just under MemoryNearLimit's 90%: a bit more memory, held for 2 minutes, fires it |
| `envforge chaos loss --env etl warehouse 30 -d 1m` | TCP retransmission timeouts: flush p95 goes from ~25ms to ~2s, yet throughput holds and nothing is lost. 30% loss hurts latency far more than 30% suggests |

`envforge chaos list --env etl` shows what is active; `envforge history --env etl` keeps the record.

**Experiments.** The same faults with a written hypothesis and a pass/fail verdict: see [experiments](experiments/README.md).

**Logs after the fact.** With the platform running, `envforge down` doesn't lose the logs:
`envforge logs --env etl --since 1h processor` reads them from Loki, and the dashboard's logs row
searches them.

**Change the load.** `ORDERS_RATE=200 envforge up ...` (after a `down`), or put the rates in `.env`
(see [.env.example](.env.example)).

**Change the code.** Edit a producer or the processor, then `envforge down` and `envforge up`. Only
the changed image is rebuilt, and the others come from the build cache.

## Clean up

```sh
envforge down -f examples/etl-pipeline/envforge.yaml --volumes   # also wipes Kafka and Postgres data
envforge doctor --fix --images                                   # optional: remove the built images
```
