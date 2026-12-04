#!/usr/bin/env python3
"""Late Drop: the attachment is plain base64."""
import base64
import os
import re
import sys

path = sys.argv[1] if len(sys.argv) > 1 else os.path.join(
    os.path.dirname(os.path.abspath(__file__)), "..", "challenges", "late-drop", "dist", "late-drop.txt")
text = base64.b64decode(open(path, "rb").read()).decode()
m = re.search(r"centrum\{[^}]+\}", text)
if not m:
    sys.exit("flag not found")
print(m.group(0))
