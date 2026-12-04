#!/usr/bin/env python3
"""Check Me: each input byte i must satisfy rol8(c ^ (0x37 + 13*i), 3) == target[i].

The target table sits in .rodata. Rather than hard-coding its offset, scan the file for bytes
that invert to "centrum{" and keep inverting until "}". Then confirm by running the binary."""
import os
import subprocess
import sys

path = sys.argv[1] if len(sys.argv) > 1 else os.path.join(
    os.path.dirname(os.path.abspath(__file__)), "..", "challenges", "check-me", "dist", "checkme")
data = open(path, "rb").read()


def invert(i, t):
    c = ((t >> 3) | (t << 5)) & 0xFF  # rotate right by 3
    return c ^ ((0x37 + 13 * i) & 0xFF)


flag = None
for off in range(len(data) - 8):
    if bytes(invert(i, data[off + i]) for i in range(8)) == b"centrum{":
        out = bytearray()
        for i in range(200):
            c = invert(i, data[off + i])
            out.append(c)
            if c == ord("}"):
                break
        flag = out.decode()
        print(f"target table at file offset {off:#x}", file=sys.stderr)
        break
if not flag:
    sys.exit("target table not found")
try:
    os.chmod(path, 0o755)
    res = subprocess.run([path, flag], capture_output=True, text=True, timeout=10)
    print(f"binary says: {res.stdout.strip()}", file=sys.stderr)
    if res.returncode != 0:
        sys.exit("the binary rejected the recovered flag")
except OSError as exc:
    print(f"could not run the binary to confirm ({exc})", file=sys.stderr)
print(flag)
