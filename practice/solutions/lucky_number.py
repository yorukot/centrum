#!/usr/bin/env python3
"""Lucky Number: the per-connection RNG is random.Random(int(time.time())) and the banner prints that time."""
import datetime
import random
import re
import socket
import sys

host = sys.argv[1] if len(sys.argv) > 1 else "127.0.0.1"
port = int(sys.argv[2]) if len(sys.argv) > 2 else 31003

sock = socket.create_connection((host, port), timeout=10)
buf = b""


def read_until(token):
    global buf
    while token not in buf:
        chunk = sock.recv(4096)
        if not chunk:
            raise SystemExit(f"connection closed; got: {buf.decode(errors='replace')}")
        buf += chunk
    head, _, buf = buf.partition(token)
    return head + token


banner = read_until(b"Your guess: ").decode()
stamp = re.search(r"Server time: (\d{4}-\d\d-\d\d \d\d:\d\d:\d\d) UTC", banner).group(1)
seed = int(datetime.datetime.strptime(stamp, "%Y-%m-%d %H:%M:%S").replace(tzinfo=datetime.timezone.utc).timestamp())
rng = random.Random(seed)
for rnd in range(5):
    sock.sendall(f"{rng.randint(1, 1_000_000)}\n".encode())
    if rnd < 4:
        read_until(b"Your guess: ")
while b"}" not in buf:
    chunk = sock.recv(4096)
    if not chunk:
        break
    buf += chunk
m = re.search(rb"centrum\{[^}]+\}", buf)
if not m:
    sys.exit(f"flag not found: {buf.decode(errors='replace')}")
print(f"seed={seed}", file=sys.stderr)
print(m.group(0).decode())
