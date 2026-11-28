"""Sensor source: simulates temperature/humidity sensors and emits readings as JSON to Kafka."""
import json
import math
import os
import random
import signal
import time

from confluent_kafka import Producer

BOOTSTRAP = os.environ.get("KAFKA_BOOTSTRAP", "localhost:9092")
TOPIC = os.environ.get("TOPIC", "sensors")
RATE = float(os.environ.get("RATE", "10"))  # readings per second, all sensors together
SENSORS = int(os.environ.get("SENSORS", "8"))

running = True


def stop(*_):
    global running
    running = False


def delivered(err, msg):
    if err is not None:
        print(f"delivery failed: {err}", flush=True)
        return
    if not os.path.exists("/tmp/healthy"):
        open("/tmp/healthy", "w").close()
        print(f"first reading delivered to {msg.topic()}[{msg.partition()}]", flush=True)


def reading(sensor, base, now):
    # A slow daily-like wave plus noise, and a rare spike to make max() interesting.
    temp = base + 3 * math.sin(now / 120 + base) + random.gauss(0, 0.4)
    if random.random() < 0.002:
        temp += random.uniform(8, 15)
    return {
        "sensor_id": sensor,
        "temperature": round(temp, 2),
        "humidity": round(min(100, max(0, 45 + random.gauss(0, 5))), 1),
        "ts": now,
    }


def main():
    signal.signal(signal.SIGTERM, stop)
    signal.signal(signal.SIGINT, stop)
    producer = Producer({"bootstrap.servers": BOOTSTRAP, "linger.ms": 50})
    sensors = {f"sensor-{n:02d}": random.uniform(18, 26) for n in range(1, SENSORS + 1)}
    print(f"{SENSORS} sensors producing to {TOPIC} at {RATE}/s via {BOOTSTRAP}", flush=True)

    sent = 0
    while running:
        sensor = random.choice(list(sensors))
        event = reading(sensor, sensors[sensor], time.time())
        producer.produce(TOPIC, key=sensor, value=json.dumps(event), on_delivery=delivered)
        producer.poll(0)
        sent += 1
        if sent % 1000 == 0:
            print(f"{sent} readings sent", flush=True)
        time.sleep(1 / RATE)

    producer.flush(10)
    print(f"stopped after {sent} readings", flush=True)


if __name__ == "__main__":
    main()
