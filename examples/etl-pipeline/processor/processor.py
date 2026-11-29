"""Stream processor: consumes orders and sensor readings from Kafka, aggregates them in
tumbling time windows and upserts the aggregates into Postgres.

Delivery: at-least-once. Offsets are committed to Kafka only after the database
transaction succeeds. If the processor dies between the two, the last batch is
processed again on restart (a known trade-off, see README.md).
"""
import json
import os
import signal
import time
from collections import defaultdict
from datetime import datetime, timezone

import psycopg
from confluent_kafka import Consumer, KafkaError, KafkaException
from confluent_kafka.admin import AdminClient, NewTopic
from prometheus_client import Counter, Gauge, Histogram, start_http_server

BOOTSTRAP = os.environ.get("KAFKA_BOOTSTRAP", "localhost:9092")
TOPICS = os.environ.get("TOPICS", "orders,sensors").split(",")
WINDOW = int(os.environ.get("WINDOW_SECONDS", "10"))
FLUSH_EVERY = float(os.environ.get("FLUSH_SECONDS", "2"))
PARTITIONS = int(os.environ.get("PARTITIONS", "3"))
METRICS_PORT = int(os.environ.get("METRICS_PORT", "8000"))

# Prometheus metrics, served on :METRICS_PORT/metrics and scraped by the envforge platform.
EVENTS = Counter("etl_events_processed_total", "Events aggregated and stored", ["topic"])
SKIPPED = Counter("etl_events_skipped_total", "Events that could not be parsed", ["topic"])
UPSERTS = Counter("etl_rows_upserted_total", "Aggregate rows upserted into Postgres", ["table"])
FLUSH = Histogram("etl_flush_duration_seconds", "Database transaction plus offset commit",
                  buckets=(0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5))
LAST_FLUSH = Gauge("etl_last_flush_timestamp_seconds", "Unix time of the last successful flush")
COMMIT_FAILURES = Counter("etl_commit_failures_total",
                          "Offset commits rejected after a rebalance: their events are processed again")
LATENCY = Gauge("etl_event_latency_seconds",
                "Age of the newest event at its flush: end-to-end delay from source to warehouse", ["topic"])

running = True


def stop(*_):
    global running
    running = False


def log(msg):
    print(msg, flush=True)


def retry(what, fn, attempts=30, delay=2):
    for i in range(1, attempts + 1):
        try:
            return fn()
        except Exception as e:  # noqa: BLE001 - any failure while the dependency starts
            if i == attempts:
                raise
            log(f"waiting for {what} ({i}/{attempts}): {e}")
            time.sleep(delay)


def ensure_topics():
    """Create the topics up front, so the consumer never subscribes to a missing topic."""
    admin = AdminClient({"bootstrap.servers": BOOTSTRAP})
    futures = admin.create_topics([NewTopic(t, num_partitions=PARTITIONS, replication_factor=1) for t in TOPICS])
    for topic, f in futures.items():
        try:
            f.result(10)
            log(f"created topic {topic}")
        except KafkaException as e:
            if e.args[0].code() != KafkaError.TOPIC_ALREADY_EXISTS:
                raise


def window_start(ts):
    return datetime.fromtimestamp(ts - ts % WINDOW, tz=timezone.utc)


class Batch:
    """Partial aggregates collected since the last flush."""

    def __init__(self):
        self.orders = defaultdict(lambda: [0, 0, 0.0])  # (window, product) -> orders, items, revenue
        self.sensors = {}  # (window, sensor) -> [readings, sum, min, max]
        self.events = 0
        self.skipped = 0
        self.per_topic = defaultdict(int)  # topic -> events
        self.newest = {}  # topic -> newest event timestamp

    def add(self, topic, raw):
        try:
            e = json.loads(raw)
            w = window_start(float(e["ts"]))
            if topic == "orders":
                agg = self.orders[(w, e["product"])]
                agg[0] += 1
                agg[1] += int(e["quantity"])
                agg[2] += int(e["quantity"]) * float(e["price"])
            elif topic == "sensors":
                t = float(e["temperature"])
                key = (w, e["sensor_id"])
                if key in self.sensors:
                    s = self.sensors[key]
                    s[0] += 1
                    s[1] += t
                    s[2] = min(s[2], t)
                    s[3] = max(s[3], t)
                else:
                    self.sensors[key] = [1, t, t, t]
            else:
                raise ValueError(f"unexpected topic {topic}")
            self.events += 1
            self.per_topic[topic] += 1
            self.newest[topic] = max(self.newest.get(topic, 0), float(e["ts"]))
        except (ValueError, KeyError, TypeError) as err:
            self.skipped += 1
            SKIPPED.labels(topic).inc()
            log(f"skipping bad event on {topic}: {err}")


ORDER_UPSERT = """
INSERT INTO order_stats (window_start, product, orders, items, revenue)
VALUES (%s, %s, %s, %s, %s)
ON CONFLICT (window_start, product) DO UPDATE SET
    orders     = order_stats.orders  + EXCLUDED.orders,
    items      = order_stats.items   + EXCLUDED.items,
    revenue    = order_stats.revenue + EXCLUDED.revenue,
    updated_at = now()
"""

SENSOR_UPSERT = """
INSERT INTO sensor_stats (window_start, sensor_id, readings, temp_sum, temp_min, temp_max)
VALUES (%s, %s, %s, %s, %s, %s)
ON CONFLICT (window_start, sensor_id) DO UPDATE SET
    readings   = sensor_stats.readings + EXCLUDED.readings,
    temp_sum   = sensor_stats.temp_sum + EXCLUDED.temp_sum,
    temp_min   = LEAST(sensor_stats.temp_min, EXCLUDED.temp_min),
    temp_max   = GREATEST(sensor_stats.temp_max, EXCLUDED.temp_max),
    updated_at = now()
"""


def flush(db, consumer, batch):
    started = time.monotonic()
    with db.transaction():
        with db.cursor() as cur:
            if batch.orders:
                cur.executemany(ORDER_UPSERT, [(w, p, *agg) for (w, p), agg in batch.orders.items()])
            if batch.sensors:
                cur.executemany(SENSOR_UPSERT, [(w, s, *agg) for (w, s), agg in batch.sensors.items()])
    # Only now that the rows are stored, tell Kafka the events are done.
    try:
        consumer.commit(asynchronous=False)
    except KafkaException as e:
        # The group took our partitions away (e.g. the process was frozen longer than the
        # session timeout: try `envforge chaos pause processor`). The rows are stored but the
        # offsets are not: whoever owns the partitions now re-reads these events, and they are
        # counted twice. That is the at-least-once trade-off; crashing would not undo it.
        if e.args[0].code() not in (KafkaError._ASSIGNMENT_LOST, KafkaError.REBALANCE_IN_PROGRESS,
                                    KafkaError.ILLEGAL_GENERATION, KafkaError.UNKNOWN_MEMBER_ID):
            raise
        COMMIT_FAILURES.inc()
        log(f"offset commit failed, partitions were reassigned ({e.args[0].str()}); "
            f"{batch.events} events will be processed again")

    FLUSH.observe(time.monotonic() - started)
    LAST_FLUSH.set_to_current_time()
    UPSERTS.labels("order_stats").inc(len(batch.orders))
    UPSERTS.labels("sensor_stats").inc(len(batch.sensors))
    now = time.time()
    for topic, n in batch.per_topic.items():
        EVENTS.labels(topic).inc(n)
        LATENCY.labels(topic).set(now - batch.newest[topic])


def main():
    signal.signal(signal.SIGTERM, stop)
    signal.signal(signal.SIGINT, stop)

    start_http_server(METRICS_PORT)
    retry("kafka", ensure_topics)
    db = retry("postgres", lambda: psycopg.connect(autocommit=True))
    consumer = Consumer({
        "bootstrap.servers": BOOTSTRAP,
        "group.id": "processor",
        "enable.auto.commit": False,
        "auto.offset.reset": "earliest",  # a new group starts from the oldest event
        # A consumer that crashes without leaving the group blocks the next rebalance until its
        # session expires. 10s instead of the default 45s keeps that wait short (see README.md).
        "session.timeout.ms": 10000,
    })
    consumer.subscribe(TOPICS)
    open("/tmp/healthy", "w").close()
    log(f"consuming {TOPICS} from {BOOTSTRAP}, {WINDOW}s windows, writing to {os.environ.get('PGHOST')}")

    batch, last_flush, last_report = Batch(), time.monotonic(), time.monotonic()
    totals = defaultdict(int)
    while running:
        for msg in consumer.consume(num_messages=500, timeout=0.5):
            if msg.error():
                log(f"kafka error: {msg.error()}")
                continue
            batch.add(msg.topic(), msg.value())

        now = time.monotonic()
        if now - last_flush >= FLUSH_EVERY and (batch.events or batch.skipped):
            flush(db, consumer, batch)
            totals["events"] += batch.events
            totals["skipped"] += batch.skipped
            totals["rows"] += len(batch.orders) + len(batch.sensors)
            batch, last_flush = Batch(), now
        if now - last_report >= 10:
            log(f"processed {totals['events']} events -> {totals['rows']} row upserts ({totals['skipped']} skipped)")
            last_report = now

    if batch.events:
        flush(db, consumer, batch)
    consumer.close()
    db.close()
    log("stopped")


if __name__ == "__main__":
    main()
