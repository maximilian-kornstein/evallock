"""Loopback-only optional collector. Deploy behind a rate-limited HTTPS proxy."""
import datetime
import hashlib
import hmac
import http.server
import json
import os
import re
import sqlite3
from pathlib import Path

PAGE = Path(__file__).with_name("index.html").read_bytes()


class Store:
    def __init__(self, path, secret):
        if len(secret) < 32:
            raise ValueError("Set EVALLOCK_SECRET to at least 32 random bytes")
        self.db = sqlite3.connect(path)
        self.secret = secret
        self.db.execute("CREATE TABLE IF NOT EXISTS installs (token BLOB PRIMARY KEY, last_month TEXT)")

    def record(self, token, month):
        if not re.fullmatch(b"[0-9a-f]{32}", token):
            raise ValueError()
        digest = hmac.digest(self.secret, token, hashlib.sha256)
        with self.db:
            self.db.execute("INSERT OR REPLACE INTO installs VALUES (?,?)", (digest, month))

    def stats(self, month):
        total, active = self.db.execute(
            "SELECT count(*), count(CASE WHEN last_month=? THEN 1 END) FROM installs", (month,)
        ).fetchone()
        return dict(installs=total, active=active, month=month)


def month():
    return datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m")


class API(http.server.BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def do_POST(self):
        if self.path != "/usage" or self.headers.get("Content-Length") != "32":
            return self.send_error(400)
        try:
            self.connection.settimeout(2)
            self.server.store.record(self.rfile.read(32), month())
        except (ValueError, TimeoutError):
            return self.send_error(400)
        self.send_response(204)
        self.end_headers()

    def do_GET(self):
        if self.path == "/":
            data, mime = PAGE, "text/html; charset=utf-8"
        elif self.path == "/stats":
            stats = self.server.store.stats(month())
            stats["repo"] = os.environ.get("EVALLOCK_REPO", "")
            data, mime = json.dumps(stats).encode(), "application/json"
        else:
            return self.send_error(404)
        self.send_response(200)
        self.send_header("Content-Type", mime)
        self.send_header("Cache-Control", "no-store")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)


if __name__ == "__main__":
    os.umask(0o077)
    server = http.server.HTTPServer(("127.0.0.1", 8765), API)
    server.store = Store(os.path.expanduser("~/.evallock-usage.db"), os.environ["EVALLOCK_SECRET"].encode())
    server.serve_forever()
