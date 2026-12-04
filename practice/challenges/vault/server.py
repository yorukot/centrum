#!/usr/bin/env python3
"""Vault (Centrum practice CTF, web 150 + 300, one service for both parts).

Part 1: /debug (listed in robots.txt and an HTML comment) dumps the config,
        including the part 1 flag and the JWT signing key.
Part 2: /api/secrets needs a JWT with role "admin". Tokens are HS256 and
        "none" is rejected, so you forge one with the key leaked in part 1.
Stateless (HMAC tokens, fixed key), so restarts and concurrency are harmless.
"""
import base64
import hashlib
import hmac
import json
import os
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

HERE = os.path.dirname(os.path.abspath(__file__))


def read(name):
    with open(os.path.join(HERE, name)) as fh:
        return fh.read().strip()


FLAG1 = read("flag1.txt")
FLAG2 = read("flag2.txt")
JWT_SECRET = "vault-dev-signing-key-4f1d9a7c2e"
STARTED = time.time()

INDEX = """<!doctype html><html><head><meta charset=utf-8><title>Vault</title>
<style>body{font-family:system-ui,sans-serif;max-width:44rem;margin:3rem auto;padding:0 1rem;color:#222}
code,pre{background:#f4f4f4;padding:0 .2rem}pre{padding:1rem}</style></head><body>
<h1>Vault</h1><p>Secrets as a service. Early access build.</p>
<h2>API</h2>
<pre>POST /api/login     {"username": "&lt;name&gt;"}   -> {"token": "&lt;JWT&gt;"}
GET  /api/me        Authorization: Bearer &lt;JWT&gt;
GET  /api/secrets   Authorization: Bearer &lt;JWT&gt;   (vault admins only)</pre>
<p>Anyone can sign up with any username and gets the <code>user</code> role.</p>
<!-- dev build: remember to switch off the /debug page before launch -->
</body></html>
"""


def b64url(data):
    return base64.urlsafe_b64encode(data).rstrip(b"=").decode()


def unb64url(text):
    return base64.urlsafe_b64decode(text + "=" * (-len(text) % 4))


def make_jwt(claims):
    head = b64url(json.dumps({"alg": "HS256", "typ": "JWT"}, separators=(",", ":")).encode())
    body = b64url(json.dumps(claims, separators=(",", ":")).encode())
    sig = hmac.new(JWT_SECRET.encode(), f"{head}.{body}".encode(), hashlib.sha256).digest()
    return f"{head}.{body}.{b64url(sig)}"


def check_jwt(token):
    """Returns (claims, error)."""
    try:
        head_b, body_b, sig_b = token.split(".")
        head = json.loads(unb64url(head_b))
        claims = json.loads(unb64url(body_b))
        sig = unb64url(sig_b)
    except (ValueError, TypeError):
        return None, "malformed token"
    if not isinstance(head, dict) or head.get("alg") != "HS256":
        return None, "unsupported alg (only HS256 is accepted)"
    good = hmac.new(JWT_SECRET.encode(), f"{head_b}.{body_b}".encode(), hashlib.sha256).digest()
    if not hmac.compare_digest(good, sig):
        return None, "bad signature"
    if not isinstance(claims, dict):
        return None, "malformed claims"
    return claims, None


class Handler(BaseHTTPRequestHandler):
    server_version = "Vault/0.9-dev"
    timeout = 30

    def log_message(self, fmt, *args):
        pass

    def send(self, status, body, ctype="text/html; charset=utf-8"):
        data = body.encode() if isinstance(body, str) else body
        self.send_response(status)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        if self.command != "HEAD":
            self.wfile.write(data)

    def send_json(self, status, obj):
        self.send(status, json.dumps(obj, indent=2) + "\n", "application/json")

    def claims(self):
        auth = self.headers.get("Authorization", "")
        if not auth.startswith("Bearer "):
            return None, "missing Authorization: Bearer <token>"
        return check_jwt(auth[len("Bearer "):].strip())

    def do_HEAD(self):
        self.do_GET()

    def do_GET(self):
        path = self.path.split("?", 1)[0]
        if path == "/healthz":
            return self.send(200, "ok\n", "text/plain")
        if path == "/":
            return self.send(200, INDEX)
        if path == "/robots.txt":
            return self.send(200, "User-agent: *\nDisallow: /debug\n", "text/plain")
        if path == "/debug":
            return self.send_json(200, {
                "service": "vault",
                "build": "0.9.0-dev",
                "debug": True,
                "uptime_seconds": int(time.time() - STARTED),
                "env": {
                    "VAULT_ENV": "development",
                    "VAULT_LISTEN": ":8000",
                    "VAULT_JWT_ALG": "HS256",
                    "VAULT_JWT_SECRET": JWT_SECRET,
                    "VAULT_ADMIN_ROLE": "admin",
                    "VAULT_RELEASE_TAG": FLAG1,
                },
            })
        if path == "/api/me":
            claims, err = self.claims()
            if err:
                return self.send_json(401, {"error": err})
            return self.send_json(200, {"claims": claims})
        if path == "/api/secrets":
            claims, err = self.claims()
            if err:
                return self.send_json(401, {"error": err})
            if claims.get("role") != "admin":
                return self.send_json(403, {"error": "vault admins only (role must be \"admin\")",
                                            "your_role": claims.get("role")})
            return self.send_json(200, {"secrets": [
                {"name": "master-key", "value": FLAG2},
                {"name": "coffee-machine-pin", "value": "1234"},
            ]})
        return self.send_json(404, {"error": "not found"})

    def do_POST(self):
        path = self.path.split("?", 1)[0]
        if path != "/api/login":
            return self.send_json(404, {"error": "not found"})
        length = min(int(self.headers.get("Content-Length") or 0), 4096)
        try:
            body = json.loads(self.rfile.read(length) or b"{}")
            username = str(body.get("username", "")).strip()
        except (ValueError, AttributeError):
            return self.send_json(400, {"error": 'send JSON: {"username": "<name>"}'})
        if not username or len(username) > 64:
            return self.send_json(400, {"error": "username must be 1-64 characters"})
        if username.lower() in {"admin", "root", "vault-admin"}:
            return self.send_json(403, {"error": "that username is reserved"})
        token = make_jwt({"sub": username, "role": "user", "iat": int(time.time())})
        return self.send_json(200, {"token": token, "role": "user"})


if __name__ == "__main__":
    ThreadingHTTPServer.daemon_threads = True
    ThreadingHTTPServer.allow_reuse_address = True
    port = int(os.environ.get("PORT", "8000"))
    print(f"vault listening on :{port}", flush=True)
    ThreadingHTTPServer(("0.0.0.0", port), Handler).serve_forever()
