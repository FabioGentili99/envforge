"""traffic: a steady stream of requests through the gateway, so there is always something to see.

Open workload: requests start on a schedule (Poisson arrivals at RATE per second), each in its
own thread, whether or not earlier ones have finished, as real users do. A closed loop (send,
wait for the answer, send the next) slows down with the system it measures, and so hides how
much a slowdown hurts: the first run of the users-latency experiment showed exactly that.
"""
import os
import random
import threading
import time
from concurrent.futures import ThreadPoolExecutor

from common import call

GATEWAY = os.environ.get("GATEWAY_URL", "http://gateway")
RATE = float(os.environ.get("RATE", "5"))  # requests per second
ITEMS = ["book", "lamp", "mug", "chair", "plant"]

lock = threading.Lock()
sent = errors = 0


def one_request():
    global sent, errors
    try:
        if random.random() < 0.8:
            # user 6 doesn't exist: about 1 order in 6 is rejected with a 422, on purpose
            body = {"user_id": random.randint(1, 6), "item": random.choice(ITEMS)}
            code, _ = call("POST", f"{GATEWAY}/api/orders", body, timeout=5)
        else:
            code, _ = call("GET", f"{GATEWAY}/api/users", timeout=5)
        failed = code >= 500
    except OSError:
        failed = True
    with lock:
        sent += 1
        errors += failed
        if sent % 300 == 0:
            print(f"{sent} requests, {errors} server errors", flush=True)


print(f"sending {RATE}/s to {GATEWAY} (open workload)", flush=True)
with ThreadPoolExecutor(max_workers=64) as pool:
    next_at = time.monotonic()
    while True:
        next_at += random.expovariate(RATE)
        time.sleep(max(0.0, next_at - time.monotonic()))
        pool.submit(one_request)
