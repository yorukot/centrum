#!/usr/bin/env python3
"""Builds dist/late-drop.txt for "Late Drop": the flag message, base64-encoded."""
import base64
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
with open(os.path.join(HERE, "flag.txt")) as fh:
    flag = fh.read().strip()
message = f"Sorry we are late! The organisers forgot to release this one. Your flag: {flag}\n"
encoded = base64.encodebytes(message.encode())  # wrapped at 76 columns
out = sys.argv[1] if len(sys.argv) > 1 else os.path.join(HERE, "dist", "late-drop.txt")
with open(out, "wb") as fh:
    fh.write(encoded)
print(f"wrote {out} ({len(encoded)} bytes)")
