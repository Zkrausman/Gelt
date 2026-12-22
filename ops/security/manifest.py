"""Module graph and root license fingerprints for the eight Linux artifacts."""
import hashlib
from pathlib import Path
import subprocess
import sys


def lines(*args):
    return subprocess.check_output(["go", *args], text=True).splitlines()


print("module\tversion\tlicense_file\tsha256")
print("gelt", sys.argv[1], "project", "-", sep="\t")
fmt = "{{with .Module}}{{.Path}}{{end}}"
used = set(lines("list", "-deps", "-tags=gelt_btc_paper,gelt_openai_costs",
                 "-f", fmt, "./cmd/..."))
for line in sorted(lines("list", "-m", "-f", "{{.Path}}\t{{.Version}}\t{{.Dir}}", "all")):
    name, version, root = line.split("\t")
    if name == "gelt":
        continue
    if name not in used:
        print(name, version, "graph-only", "-", sep="\t")
        continue
    licenses = sorted(Path(root).glob("LICENSE*")) if root else []
    if not licenses:
        sys.exit("ERROR missing-license " + name)
    for path in licenses:
        if path.is_symlink() or not path.is_file():
            sys.exit("ERROR invalid-license " + name)
        print(name, version, path.name, hashlib.sha256(path.read_bytes()).hexdigest(), sep="\t")
