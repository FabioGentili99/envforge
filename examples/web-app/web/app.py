"""A small web app: page views counted in Redis, Prometheus metrics, standard library only.

Talks to Redis with a few lines of its wire protocol (RESP) instead of a client library,
so the image builds in seconds and every byte on the wire is visible in the code.
"""
import json
import os
import socket
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

REDIS_HOST = os.environ.get("REDIS_HOST", "cache")
REDIS_PORT = int(os.environ.get("REDIS_PORT", "6379"))
GREETING = os.environ.get("GREETING", "Hello from envforge")

lock = threading.Lock()
requests_total = {}  # (path, code) -> count
duration_sum = 0.0
duration_count = 0


def redis(*args):
    """Sends one command and returns the reply (integers and bulk strings only)."""
    cmd = f"*{len(args)}\r\n" + "".join(f"${len(str(a))}\r\n{a}\r\n" for a in args)
    with socket.create_connection((REDIS_HOST, REDIS_PORT), timeout=2) as s:
        s.sendall(cmd.encode())
        reply = s.makefile("rb").readline().decode().rstrip("\r\n")
    if reply.startswith(":"):
        return int(reply[1:])
    if reply.startswith("-"):
        raise RuntimeError(reply[1:])
    return reply


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        start = time.monotonic()
        try:
            if self.path == "/health":
                self.reply(200, {"status": "ok"})
            elif self.path == "/metrics":
                self.metrics()
            elif self.path.startswith("/api/visits"):
                visits = redis("INCR", "visits")
                self.reply(200, {"message": GREETING, "visits": visits, "served_by": socket.gethostname()})
            else:
                self.reply(404, {"error": "not found"})
        except (OSError, RuntimeError) as e:
            self.reply(503, {"error": f"redis unavailable: {e}"})
        finally:
            if self.path not in ("/health", "/metrics"):
                global duration_sum, duration_count
                with lock:
                    duration_sum += time.monotonic() - start
                    duration_count += 1

    def reply(self, code, body):
        if self.path not in ("/health", "/metrics"):
            with lock:
                key = (self.path.split("?")[0], code)
                requests_total[key] = requests_total.get(key, 0) + 1
        data = json.dumps(body).encode() + b"\n"
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def metrics(self):
        """Prometheus text format, written by hand."""
        lines = ["# HELP web_requests_total Requests served, by path and status code.",
                 "# TYPE web_requests_total counter"]
        with lock:
            for (path, code), n in sorted(requests_total.items()):
                lines.append(f'web_requests_total{{path="{path}",code="{code}"}} {n}')
            lines += ["# HELP web_request_duration_seconds Time to serve a request.",
                      "# TYPE web_request_duration_seconds summary",
                      f"web_request_duration_seconds_sum {duration_sum}",
                      f"web_request_duration_seconds_count {duration_count}"]
        data = ("\n".join(lines) + "\n").encode()
        self.send_response(200)
        self.send_header("Content-Type", "text/plain; version=0.0.4")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def log_message(self, fmt, *args):
        if self.path not in ("/health", "/metrics"):
            print(f"{self.address_string()} {fmt % args}", flush=True)


if __name__ == "__main__":
    port = int(os.environ.get("PORT", "8000"))
    print(f"listening on :{port}, redis at {REDIS_HOST}:{REDIS_PORT}", flush=True)
    ThreadingHTTPServer(("", port), Handler).serve_forever()
