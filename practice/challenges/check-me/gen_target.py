#!/usr/bin/env python3
"""Writes target.h for checkme.c: the flag run through the per-byte transform."""
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
with open(os.path.join(HERE, "flag.txt")) as fh:
    flag = fh.read().strip().encode()


def transform(i, c):
    c ^= (0x37 + 13 * i) & 0xFF        # position-dependent XOR key
    return ((c << 3) | (c >> 5)) & 0xFF  # rotate left by 3


target = [transform(i, c) for i, c in enumerate(flag)]
body = ", ".join(f"0x{b:02x}" for b in target)
out = sys.argv[1] if len(sys.argv) > 1 else os.path.join(HERE, "target.h")
with open(out, "w") as fh:
    fh.write(f"#define FLAG_LEN {len(flag)}\nstatic const unsigned char target[FLAG_LEN] = {{ {body} }};\n")
print(f"wrote {out}")
