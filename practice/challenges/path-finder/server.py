#!/usr/bin/env python3
"""Path Finder (Centrum practice CTF, web 150).

A file-sharing page that serves downloads from /app/files. The download
endpoint "sanitises" the name by stripping "../" once and leading slashes,
which nested sequences such as "....//" survive. The flag is /flag.txt.
"""
import html
import os
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qs, urlsplit

FILES_DIR = "/app/files"

STYLE = """<style>body{font-family:system-ui,sans-serif;max-width:42rem;margin:3rem auto;padding:0 1rem;color:#222}
a{color:#0b62d6}code{background:#f4f4f4;padding:0 .2rem}.muted{color:#777}</style>"""


def sanitise(name):
    name = name.replace("../", "")  # no climbing out of the shared folder!
    return name.lstrip("/")         # and no absolute paths either


class Handler(BaseHTTPRequestHandler):
    server_version = "PathFinder/1.0"
    timeout = 30

    def log_message(self, fmt, *args):
        pass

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

    def do_HEAD(self):
        self.do_GET()

    def do_GET(self):
        url = urlsplit(self.path)
        if url.path == "/healthz":
            return self.send(200, "ok\n", "text/plain")
        if url.path == "/":
            names = sorted(n for n in os.listdir(FILES_DIR) if os.path.isfile(os.path.join(FILES_DIR, n)))
            rows = "".join(
                f'<li><a href="/download?file={html.escape(n)}">{html.escape(n)}</a> '
                f'<span class=muted>({os.path.getsize(os.path.join(FILES_DIR, n))} bytes)</span></li>'
                for n in names)
            return self.send(200, f"""<!doctype html><html><head><meta charset=utf-8><title>Path Finder</title>{STYLE}</head>
<body><h1>Path Finder</h1><p>Team file drop. Everything in the shared folder is public; everything else is not.</p>
<ul>{rows}</ul><p class=muted>Downloads: <code>/download?file=&lt;name&gt;</code></p></body></html>""")
        if url.path == "/download":
            requested = parse_qs(url.query).get("file", [""])[0]
            name = sanitise(requested)
            if not name:
                return self.send(400, "missing ?file=\n", "text/plain")
            path = os.path.join(FILES_DIR, name)
            try:
                with open(path, "rb") as fh:
                    data = fh.read(1 << 20)
            except (OSError, ValueError):
                return self.send(404, f"No such file in the shared folder: {name}\n", "text/plain; charset=utf-8")
            base = os.path.basename(name).replace('"', "") or "download"
            return self.send(200, data, "application/octet-stream",
                             {"Content-Disposition": f'attachment; filename="{base}"'})
        return self.send(404, "not found\n", "text/plain")


if __name__ == "__main__":
    ThreadingHTTPServer.daemon_threads = True
    ThreadingHTTPServer.allow_reuse_address = True
    port = int(os.environ.get("PORT", "8000"))
    print(f"path-finder listening on :{port}", flush=True)
    ThreadingHTTPServer(("0.0.0.0", port), Handler).serve_forever()
