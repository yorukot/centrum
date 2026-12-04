#!/usr/bin/env python3
"""Admin Notes (Centrum practice CTF, web 100).

A tiny note-taking app. Notes are listed per user, but fetching a single note
never checks who owns it (IDOR). The admin's first note holds the flag.
Stateless: sessions are HMAC-signed usernames, so restarts and concurrent
clients are harmless.
"""
import hashlib
import hmac
import html
import json
import os
import re
import secrets
from http.cookies import SimpleCookie
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qs

HERE = os.path.dirname(os.path.abspath(__file__))
with open(os.path.join(HERE, "flag.txt")) as fh:
    FLAG = fh.read().strip()

SESSION_KEY = b"admin-notes/session-signing-key/v1"
USERS = {
    "guest": "guest",
    "admin": secrets.token_hex(24),  # nobody gets to log in as admin
    "alice": secrets.token_hex(24),
    "bob": secrets.token_hex(24),
}
NOTES = {
    1: ("admin", "Flag backup", f"Keep this safe, do not share: {FLAG}"),
    2: ("admin", "TODO", "- rotate the guest password\n- add owner checks to /notes/<id> (later)"),
    3: ("alice", "Groceries", "eggs, milk, coffee (a lot of coffee)"),
    4: ("bob", "Standup", "Blocked on the notes API review again."),
    5: ("alice", "Ideas", "Dark mode. Markdown. Sharing links?"),
    6: ("guest", "Welcome!", "Hi guest! Your notes are private: only you can see them."),
    7: ("guest", "Shopping list", "batteries, tape, a better password manager"),
}

STYLE = """<style>body{font-family:system-ui,sans-serif;max-width:42rem;margin:3rem auto;padding:0 1rem;color:#222}
a{color:#0b62d6}pre{background:#f4f4f4;padding:1rem;white-space:pre-wrap}
input{padding:.4rem;margin:.2rem 0}button{padding:.4rem 1rem}.muted{color:#777}</style>"""


def sign(user):
    mac = hmac.new(SESSION_KEY, user.encode(), hashlib.sha256).hexdigest()
    return f"{user}.{mac}"


def verify(token):
    user, _, mac = (token or "").rpartition(".")
    if user in USERS and hmac.compare_digest(sign(user), token or ""):
        return user
    return None


def page(title, body):
    return f"<!doctype html><html><head><meta charset=utf-8><title>{html.escape(title)}</title>{STYLE}</head><body><h1>Admin Notes</h1>{body}</body></html>"


class Handler(BaseHTTPRequestHandler):
    server_version = "AdminNotes/1.0"
    timeout = 30

    def log_message(self, fmt, *args):
        pass

    # --- helpers -----------------------------------------------------------
    def send(self, status, body, ctype="text/html; charset=utf-8", headers=None):
        data = body.encode() if isinstance(body, str) else body
        self.send_response(status)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(data)))
        for k, v in (headers or {}).items():
            self.send_header(k, v)
        self.end_headers()
        if self.command != "HEAD":
            self.wfile.write(data)

    def send_json(self, status, obj):
        self.send(status, json.dumps(obj, indent=2) + "\n", "application/json")

    def redirect(self, where, headers=None):
        h = {"Location": where}
        h.update(headers or {})
        self.send(302, "", headers=h)

    def user(self):
        cookie = SimpleCookie(self.headers.get("Cookie", ""))
        return verify(cookie["session"].value) if "session" in cookie else None

    # --- routes ------------------------------------------------------------
    def do_HEAD(self):
        self.do_GET()

    def do_GET(self):
        path = self.path.split("?", 1)[0]
        user = self.user()
        if path == "/healthz":
            return self.send(200, "ok\n", "text/plain")
        if path == "/":
            return self.redirect("/notes" if user else "/login")
        if path == "/login":
            return self.send(200, page("Login", """
<p>Sign in to read your notes.</p>
<form method=post action=/login>
<div><input name=username placeholder=username></div>
<div><input name=password type=password placeholder=password></div>
<button>Sign in</button></form>
<p class=muted>Just looking around? Use the demo account <code>guest</code> / <code>guest</code>.</p>"""))
        if path == "/logout":
            return self.redirect("/login", {"Set-Cookie": "session=; Path=/; Max-Age=0"})
        if not user:
            if path.startswith("/api/"):
                return self.send_json(401, {"error": "login required"})
            return self.redirect("/login")
        if path == "/notes":
            items = "".join(
                f'<li><a href="/notes/{nid}">{html.escape(title)}</a></li>'
                for nid, (owner, title, _) in NOTES.items() if owner == user)
            return self.send(200, page("Your notes", f"""
<p>Signed in as <b>{html.escape(user)}</b> &middot; <a href=/logout>log out</a></p>
<h2>Your notes</h2><ul>{items}</ul>
<p class=muted>Also available as JSON: <code>/api/notes</code> and <code>/api/notes/&lt;id&gt;</code>.</p>"""))
        if path == "/api/notes":
            return self.send_json(200, [
                {"id": nid, "title": title} for nid, (owner, title, _) in NOTES.items() if owner == user])
        m = re.fullmatch(r"/(api/)?notes/(\d+)", path)
        if m:
            note = NOTES.get(int(m.group(2)))
            if not note:
                return self.send_json(404, {"error": "no such note"}) if m.group(1) else \
                    self.send(404, page("Not found", "<p>No such note.</p>"))
            owner, title, body = note  # BUG: owner is never compared with the session user
            nid = int(m.group(2))
            if m.group(1):
                return self.send_json(200, {"id": nid, "owner": owner, "title": title, "body": body})
            return self.send(200, page(title, f"""
<p><a href=/notes>&larr; back</a></p><h2>{html.escape(title)}</h2>
<p class=muted>note #{nid} by {html.escape(owner)}</p><pre>{html.escape(body)}</pre>"""))
        return self.send(404, page("Not found", "<p>Nothing here.</p>"))

    def do_POST(self):
        path = self.path.split("?", 1)[0]
        if path != "/login":
            return self.send(405, "method not allowed\n", "text/plain")
        length = min(int(self.headers.get("Content-Length") or 0), 4096)
        raw = self.rfile.read(length).decode(errors="replace")
        if "json" in (self.headers.get("Content-Type") or ""):
            try:
                form = {k: str(v) for k, v in json.loads(raw).items()}
            except (ValueError, AttributeError):
                form = {}
        else:
            form = {k: v[0] for k, v in parse_qs(raw).items()}
        name, password = form.get("username", ""), form.get("password", "")
        if name in USERS and hmac.compare_digest(USERS[name], password):
            return self.redirect("/notes", {"Set-Cookie": f"session={sign(name)}; Path=/; HttpOnly; SameSite=Lax"})
        return self.send(403, page("Login failed", '<p>Wrong username or password. <a href="/login">Try again</a>.</p>'))


if __name__ == "__main__":
    ThreadingHTTPServer.daemon_threads = True
    ThreadingHTTPServer.allow_reuse_address = True
    port = int(os.environ.get("PORT", "8000"))
    print(f"admin-notes listening on :{port}", flush=True)
    ThreadingHTTPServer(("0.0.0.0", port), Handler).serve_forever()
