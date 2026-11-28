"""Order source: emits random e-commerce orders as JSON to a Kafka topic."""
import json
import os
import random
import signal
import time
import uuid

from confluent_kafka import Producer

BOOTSTRAP = os.environ.get("KAFKA_BOOTSTRAP", "localhost:9092")
TOPIC = os.environ.get("TOPIC", "orders")
RATE = float(os.environ.get("RATE", "5"))  # events per second

PRODUCTS = {"keyboard": 49.90, "mouse": 19.90, "monitor": 189.00, "laptop": 899.00, "headset": 59.50}
CUSTOMERS = [f"c{n:03d}" for n in range(1, 51)]

running = True


def stop(*_):
    global running
    running = False


def delivered(err, msg):
    if err is not None:
        print(f"delivery failed: {err}", flush=True)
        return
    # The health check passes once the first event is acknowledged by Kafka.
    if not os.path.exists("/tmp/healthy"):
        open("/tmp/healthy", "w").close()
        print(f"first event delivered to {msg.topic()}[{msg.partition()}]", flush=True)


def main():
    signal.signal(signal.SIGTERM, stop)
    signal.signal(signal.SIGINT, stop)
    producer = Producer({"bootstrap.servers": BOOTSTRAP, "linger.ms": 50})
    print(f"producing to {TOPIC} at {RATE}/s via {BOOTSTRAP}", flush=True)

    sent = 0
    while running:
        product = random.choice(list(PRODUCTS))
        order = {
            "order_id": str(uuid.uuid4()),
            "customer": random.choice(CUSTOMERS),
            "product": product,
            "quantity": random.choices([1, 2, 3, 5], weights=[70, 20, 7, 3])[0],
            "price": PRODUCTS[product],
            "ts": time.time(),
        }
        # Key by customer: all orders of a customer land on the same partition, in order.
        producer.produce(TOPIC, key=order["customer"], value=json.dumps(order), on_delivery=delivered)
        producer.poll(0)
        sent += 1
        if sent % 500 == 0:
            print(f"{sent} orders sent", flush=True)
        time.sleep(random.expovariate(RATE))  # Poisson arrivals, average RATE per second

    producer.flush(10)
    print(f"stopped after {sent} orders", flush=True)


if __name__ == "__main__":
    main()
