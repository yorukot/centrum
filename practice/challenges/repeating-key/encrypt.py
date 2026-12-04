#!/usr/bin/env python3
"""Builds dist/message.enc for "Repeating Key": repeating-key XOR of the flag plus a short note."""
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
KEY = bytes.fromhex("8e2bd1576af319")  # 7 bytes, shorter than the known prefix "centrum{"

with open(os.path.join(HERE, "flag.txt")) as fh:
    flag = fh.read().strip()
plaintext = (
    f"{flag}\n"
    "Status report: the new link cipher is live. Every message is XORed with our\n"
    "team key, repeated as often as needed. The intern swears this is as good as a\n"
    "one-time pad. Please do not tell him otherwise.\n"
).encode()
ciphertext = bytes(b ^ KEY[i % len(KEY)] for i, b in enumerate(plaintext))
out = sys.argv[1] if len(sys.argv) > 1 else os.path.join(HERE, "dist", "message.enc")
with open(out, "wb") as fh:
    fh.write(ciphertext)
print(f"wrote {out} ({len(ciphertext)} bytes)")
