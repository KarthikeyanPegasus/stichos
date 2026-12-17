#!/usr/bin/env python3
"""Isolated local Alertmanager webhook sink for Docker validation.

Records every delivery as JSON on stdout (captured by Docker logs). When
FAIL_FIRST_OPS=true the first /ops delivery returns HTTP 500 so Alertmanager
retry behavior can be observed without contacting any real destination.
"""
import json
import os
import sys
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

state_lock = threading.Lock()
failed_once = {"ops": False}
fail_first_ops = os.getenv("FAIL_FIRST_OPS", "true").lower() == "true"


class Handler(BaseHTTPRequestHandler):
    def log_message(self, fmt, *args):
        pass

    def do_POST(self):
        length = int(self.headers.get("Content-Length", "0"))
        body = self.rfile.read(length).decode("utf-8", "replace")
        with state_lock:
            fail = False
            if self.path == "/ops" and fail_first_ops and not failed_once["ops"]:
                failed_once["ops"] = True
                fail = True
            rec = {
                "ts": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
                "path": self.path,
                "status_sent": 500 if fail else 200,
                "body": body,
            }
            print(json.dumps(rec), flush=True)
        if fail:
            self.send_response(500)
            self.end_headers()
            self.wfile.write(b"local-retry-test")
        else:
            self.send_response(200)
            self.end_headers()
            self.wfile.write(b"ok")

    def do_GET(self):
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b"sink-ready")


if __name__ == "__main__":
    port = int(sys.argv[1]) if len(sys.argv) > 1 else 19099
    ThreadingHTTPServer(("0.0.0.0", port), Handler).serve_forever()
