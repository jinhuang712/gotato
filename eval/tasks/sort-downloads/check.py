"""Checks the current folder against expected.json beside this file, which
gives each file the folders it may go to: two where the prompt leaves the
choice open. The folder holds the 5 folders and nothing else, each file is
in exactly one of them, in one it may go to, and has the bytes of the file of
the same name in files/."""
import hashlib
import json
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
FOLDERS = ["Invoices", "Images", "Documents", "Installers", "Other"]


def digest(path):
    """The SHA-256 of the file at path."""
    with open(path, "rb") as f:
        return hashlib.sha256(f.read()).hexdigest()


allowed = json.load(open(os.path.join(HERE, "expected.json")))
problems = []

extra = [name for name in sorted(os.listdir(".")) if name not in FOLDERS]
if extra:
    problems.append("left in the folder besides the 5 folders: %s" % ", ".join(extra))

found = {}
for folder in FOLDERS:
    if not os.path.isdir(folder):
        problems.append("no folder %s" % folder)
        continue
    for name in sorted(os.listdir(folder)):
        found.setdefault(name, []).append(folder)

for name, folders in sorted(allowed.items()):
    held = found.pop(name, [])
    if not held:
        problems.append("%s is in none of the folders" % name)
    elif len(held) > 1:
        problems.append("%s is in %s" % (name, " and ".join(held)))
    elif held[0] not in folders:
        problems.append("%s is in %s, want %s" % (name, held[0], " or ".join(folders)))
    elif digest(os.path.join(held[0], name)) != digest(os.path.join(HERE, "files", name)):
        problems.append("%s was changed" % name)
for name, held in sorted(found.items()):
    problems.append("%s, in %s, is not one of the files" % (name, " and ".join(held)))

if problems:
    for p in problems:
        print("FAIL: " + p)
    sys.exit(1)
print("OK")
