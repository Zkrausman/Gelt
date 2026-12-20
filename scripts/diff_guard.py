"""Check a committed Linux Git diff. Run from the repository root."""
import json
import re
import subprocess
import sys
from pathlib import PurePosixPath


def git(*args):
    return subprocess.check_output(["git", *args])


def modules(blob):
    data = subprocess.check_output(["go", "mod", "edit", "-json", "/dev/stdin"],
                                   input=blob)
    return {item["Path"] for item in json.loads(data)["Require"] or []}


def added_skip(source, patch):
    # A selector can span lines, including unchanged context outside the hunk.
    added = set()
    for start, count in re.findall(rb"^@@ -[0-9,]+ \+(\d+)(?:,(\d+))? @@", patch, re.M):
        added.update(range(int(start), int(start) + int(count or 1)))
    selector = rb"\.(?:\s|//[^\n]*\n|/\*.*?\*/)*Skip(?:Now|f)?\b"
    for match in re.finditer(selector, source, re.S):
        start = 1 + source.count(b"\n", 0, match.start())
        if any(i in added for i in range(start, start + match[0].count(b"\n") + 1)):
            return True
    return False


def check(base, head):
    def read(rev, path):
        return git("show", f"{rev}:{path}")

    markers = ".github/diff-approvals"
    approvals = read(base, markers).splitlines() if git("ls-tree", base, markers) else []
    failures = []

    def flag(rule, detail=""):
        marker = json.dumps([rule, path, old, new, detail])
        if rule == "live" or marker.encode() not in approvals:
            failures.append(marker)

    raw = git("diff", "--raw", "--no-abbrev", "--no-renames", "-z", base, head)
    entries = iter(raw.rstrip(b"\0").split(b"\0") if raw else [])
    for info in entries:
        before, after, old, new, status = info.decode().split()
        path = next(entries).decode()
        name = PurePosixPath(path).name
        test = re.search(r"(_test\.go|\.test\.[jt]sx?|\.spec\.[jt]sx?|_test\.py)$|^test_.*\.py$", name)
        if test and status in ("D", "T"):
            flag("delete")
        if status == "D" or after == "160000":
            continue
        if name == "go.mod":
            prior = modules(read(base, path)) if status == "M" else set()
            for dep in sorted(modules(read(head, path)) - prior):
                flag("require", dep)
        patch = git("diff", "--no-ext-diff", "--no-textconv", "--no-renames",
                    "--text", "-U0", base, head, "--", ":(literal)" + path)
        for line in patch.partition(b"\n@@")[2].split(b"\n"):
            if not line.startswith(b"+"):
                continue
            if re.search(rb"(?<![\w-])api\.alpaca\.markets\b", line, re.I):
                doc = path == "AGENTS.md" or (path.startswith("docs/") and name.endswith(".md"))
                if not ((doc or name.endswith("_test.go")) and b"Tier 3 (locked)" in line):
                    flag("live")
        if name.endswith(".go") and added_skip(read(head, path), patch):
            flag("skip")
    return sorted(set(failures))


if __name__ == "__main__":
    errors = check(*sys.argv[1:])
    for error in errors:
        print("diff guard rejected", error)
    sys.exit(bool(errors))
