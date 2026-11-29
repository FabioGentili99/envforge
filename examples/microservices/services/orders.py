"""orders: accepts orders, after checking with the users service that the user exists.

Every order is a call to another service over the network: the latency, timeouts and errors
of `users` show up here (orders_downstream_* metrics), which is what the experiments look at.
"""
import itertools
import os
import threading
import time

from common import Metrics, call, serve

USERS_URL = os.environ.get("USERS_URL", "http://users:8000")
TIMEOUT = float(os.environ.get("USERS_TIMEOUT", "2"))
metrics = Metrics("orders")
orders, ids, lock = [], itertools.count(1), threading.Lock()


def create_order(_req, body):
    if not body or "user_id" not in body or "item" not in body:
        return 400, {"error": "need user_id and item"}
    start = time.monotonic()
    try:
        code, user = call("GET", f"{USERS_URL}/users/{body['user_id']}", timeout=TIMEOUT)
        outcome = "ok" if code == 200 else str(code)
    except OSError as e:  # timeout, connection refused, DNS failure
        code, user, outcome = 0, None, "unreachable"
        print(f"users unreachable: {e}", flush=True)
    metrics.observe("downstream_duration", time.monotonic() - start, service="users")
    metrics.inc("downstream_calls", service="users", outcome=outcome)
    if code == 404:
        return 422, {"error": f"unknown user {body['user_id']}"}
    if code != 200:
        return 503, {"error": "users service unavailable"}
    with lock:
        order = {"id": next(ids), "user": user["name"], "item": body["item"]}
        orders.append(order)
    return 201, order


def list_orders(_req, _body):
    with lock:
        return 200, orders[-20:]


if __name__ == "__main__":
    serve(int(os.environ.get("PORT", "8000")), metrics, {
        ("POST", "/orders"): create_order,
        ("GET", "/orders"): list_orders,
    })
