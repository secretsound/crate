"""Stage a variant of a working-tree file without touching the working copy."""
import subprocess
import sys


def stage(path, replacements):
    text = open(path, encoding="utf-8").read()
    for old, new in replacements:
        if old not in text:
            sys.exit(f"{path}: pattern not found:\n{old[:300]}")
        text = text.replace(old, new, 1)
    sha = subprocess.run(["git", "hash-object", "-w", "--stdin"], input=text.encode(), capture_output=True, check=True).stdout.decode().strip()
    subprocess.run(["git", "update-index", "--add", "--cacheinfo", f"100644,{sha},{path}"], check=True)
    print(f"staged variant of {path}")
