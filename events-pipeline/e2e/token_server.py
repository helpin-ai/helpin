"""Loopback-only fixture for the capture registry and live verification."""
import json
import sys
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

registry = json.loads((Path(sys.argv[1]) / "tokens.json").read_text())


class Registry(BaseHTTPRequestHandler):
    def respond(self, status, data):
        body = json.dumps(data).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        if self.path != "/tokens.json":
            return self.respond(404, {})
        self.respond(200, registry)

    def do_POST(self):
        if self.path != "/tokens.json/verify" or self.headers.get("Authorization") != "Bearer fixture-capture":
            return self.respond(403, {})
        request = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        for item in registry["tokens"]:
            if (request["installation_id"] == item["id"]
                    and request["widget_key"] == item["client_secret"]
                    and request["workspace_id"] == item["workspace_id"]
                    and request["event_hash"] in item["event_hashes"]):
                return self.respond(200, {"verified": []})
        self.respond(403, {})


ThreadingHTTPServer(("127.0.0.1", 18080), Registry).serve_forever()
