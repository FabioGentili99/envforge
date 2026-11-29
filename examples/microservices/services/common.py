"""Shared by the services: a JSON HTTP server with Prometheus metrics, standard library only."""
import json
import threading
import time
import urllib.error
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

BUCKETS = (0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5)


class Metrics:
    """Counters and histograms in the Prometheus text format, written by hand."""

    def __init__(self, prefix):
        self.prefix, self.lock = prefix, threading.Lock()
        self.counters, self.hist = {}, {}

    def inc(self, name, **labels):
        key = (name, tuple(sorted(labels.items())))
        with self.lock:
            self.counters[key] = self.counters.get(key, 0) + 1

    def observe(self, name, seconds, **labels):
        key = (name, tuple(sorted(labels.items())))
        with self.lock:
            h = self.hist.setdefault(key, [[0] * len(BUCKETS), 0.0, 0])
            for i, b in enumerate(BUCKETS):
                if seconds <= b:
                    h[0][i] += 1
            h[1] += seconds
            h[2] += 1

    def render(self):
        def fmt(labels, extra=()):
            items = list(labels) + list(extra)
            return "{" + ",".join(f'{k}="{v}"' for k, v in items) + "}" if items else ""

        out = []
        with self.lock:
            for (name, labels), n in sorted(self.counters.items()):
                out.append(f"{self.prefix}_{name}_total{fmt(labels)} {n}")
            for (name, labels), (counts, total, count) in sorted(self.hist.items()):
                m = f"{self.prefix}_{name}_seconds"
                for b, c in zip(BUCKETS, counts):
                    out.append(f"{m}_bucket{fmt(labels, [('le', b)])} {c}")
                out.append(f"{m}_bucket{fmt(labels, [('le', '+Inf')])} {count}")
                out.append(f"{m}_sum{fmt(labels)} {total}")
                out.append(f"{m}_count{fmt(labels)} {count}")
        return "\n".join(out) + "\n"


def serve(port, metrics, routes):
    """routes: {(method, path prefix): handler(request, body) -> (code, json)}, matched in order."""

    class Handler(BaseHTTPRequestHandler):
        def handle_any(self, method):
            if self.path == "/metrics":
                return self.send(200, metrics.render(), "text/plain; version=0.0.4")
            if self.path == "/health":
                return self.send(200, json.dumps({"status": "ok"}))
            length = int(self.headers.get("Content-Length") or 0)
            body = json.loads(self.rfile.read(length) or b"null") if length else None
            start = time.monotonic()
            for (m, prefix), fn in routes.items():
                if m == method and self.path.startswith(prefix):
                    try:
                        code, data = fn(self, body)
                    except Exception as e:  # noqa: BLE001 - report any failure as a 500
                        code, data = 500, {"error": str(e)}
                    break
            else:
                code, data = 404, {"error": "not found"}
            route = self.path.split("?")[0].rstrip("0123456789")  # /users/3 -> /users/
            metrics.inc("requests", method=method, route=route, code=code)
            metrics.observe("request_duration", time.monotonic() - start, method=method, route=route)
            self.send(code, json.dumps(data))

        def do_GET(self):
            self.handle_any("GET")

        def do_POST(self):
            self.handle_any("POST")

        def send(self, code, text, ctype="application/json"):
            data = (text if text.endswith("\n") else text + "\n").encode()
            self.send_response(code)
            self.send_header("Content-Type", ctype)
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

        def log_message(self, *args):
            pass  # access logs would drown the interesting lines

    print(f"listening on :{port}", flush=True)
    ThreadingHTTPServer(("", port), Handler).serve_forever()


def call(method, url, body=None, timeout=2.0):
    """A JSON HTTP call; returns (status code, decoded body). Network errors raise OSError."""
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(url, data=data, method=method, headers={"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            return r.status, json.loads(r.read() or b"null")
    except urllib.error.HTTPError as e:
        return e.code, json.loads(e.read() or b"null")
