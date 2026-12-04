#!/usr/bin/env python3
"""Repeating Key: XOR the known prefix "centrum{" with the ciphertext to get the key, trying key lengths 1-8."""
import os
import re
import sys

path = sys.argv[1] if len(sys.argv) > 1 else os.path.join(
    os.path.dirname(os.path.abspath(__file__)), "..", "challenges", "repeating-key", "dist", "message.enc")
ct = open(path, "rb").read()
crib = b"centrum{"
for klen in range(1, len(crib) + 1):
    key = bytes(ct[i] ^ crib[i] for i in range(klen))
    pt = bytes(b ^ key[i % klen] for i, b in enumerate(ct))
    if not pt.startswith(crib):
        continue  # the crib bytes beyond the key length disagree
    if all(32 <= b < 127 or b in b"\n\r\t" for b in pt):
        m = re.search(rb"centrum\{[^}]+\}", pt)
        if m:
            print(f"key length {klen}, key {key.hex()}", file=sys.stderr)
            print(m.group(0).decode())
            sys.exit(0)
sys.exit("no key found")
