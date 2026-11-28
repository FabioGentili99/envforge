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

**Change the load.** `ORDERS_RATE=200 envforge up ...` (after a `down`), or put the rates in `.env`
(see [.env.example](.env.example)).

**Change the code.** Edit a producer or the processor, then `envforge down` and `envforge up`. Only
the changed image is rebuilt, and the others come from the build cache.

## Clean up

```sh
envforge down -f examples/etl-pipeline/envforge.yaml --volumes   # also wipes Kafka and Postgres data
envforge doctor --fix --images                                   # optional: remove the built images
```
