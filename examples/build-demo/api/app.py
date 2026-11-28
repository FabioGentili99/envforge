"""A tiny HTTP API using only the standard library."""
import json
import os
import socket
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

visits = 0


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        global visits
        if self.path == "/health":
            return self.reply(200, {"status": "ok"})
        visits += 1
        self.reply(200, {
            "message": os.environ.get("GREETING", "hello"),
            "served_by": socket.gethostname(),
            "visits": visits,
        })

    def reply(self, code, body):
        data = json.dumps(body).encode() + b"\n"
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def log_message(self, fmt, *args):
        if self.path != "/health":
            print(f"{self.address_string()} {fmt % args}", flush=True)


if __name__ == "__main__":
    port = int(os.environ.get("PORT", "8000"))
    print(f"listening on :{port}", flush=True)
    ThreadingHTTPServer(("", port), Handler).serve_forever()
