"""Check a committed Linux Git diff. Run from the repository root."""
from collections import Counter
from datetime import datetime, timedelta, timezone
import json
import posixpath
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


def guides(base, head):
    tree = set(git("ls-tree", "-rtz", "--name-only", head).decode().split("\0"))
    today = datetime.now(timezone.utc).date()
    valid = {str(today - timedelta(days=n)) for n in range(91)}
    broker = "pkg/broker/AGENTS.md"
    if broker not in tree and git("ls-tree", base, broker):
        yield "freshness", broker
    cli = {"./gelt.exe help offline": "cmd/gelt/offline_help.go", "./gelt.exe test-suite": "cmd/gelt/main.go"}
    for path in sorted(p for p in tree if PurePosixPath(p).name == "AGENTS.md"):
        doc = git("show", f"{head}:{path}").decode()
        if path == "AGENTS.md" and (len(doc.encode()) > 8192 or len(doc.splitlines()) > 150):
            yield "guide-size", path
        stamps = re.findall(r"^last_verified: (.*)$", doc, re.M)
        if (path == broker or stamps) and (len(stamps) != 1 or stamps[0] not in valid):
            yield "freshness", path
        refs = [posixpath.join(posixpath.dirname(path), p.split("#")[0])
                for p in re.findall(r"\]\((?!\w+:|#)([^)]+)\)", doc)]
        for code in re.findall(r"`([^`\n]+)`", doc):
            cmd = code.split()
            if code.startswith(("python3 ", "sh ", "bash ")) and len(cmd) > 1:
                refs.append(cmd[1])
            elif re.match(r"(?!log/slog$)[\w.-]+/|^[\w.-]+\.(?:md|go|py|sh)$", code):
                refs.append(cli.get(code, cmd[0]))
        for ref in sorted(set(map(posixpath.normpath, refs)) - tree):
            yield "dead-path", path, ref


def dropped(source):
    # Textual tripwire for direct status branches, not Go data flow or proof of persistence.
    hits = Counter()
    failure = r"!=|<\s*200|>=?\s*(?:299|[345]\d\d|http\.Status(?:MultipleChoices|BadRequest|InternalServerError))"
    for fn in re.split(r"(?m)^func ", re.sub(r"//[^\n]*", "", source.decode())):
        for m in re.finditer(r"\bif\s+(\w+)\.StatusCode\s*(?:" + failure + r")[^{]*\{([^}]*)", fn):
            body = m[1] + r"\.Body"
            discard = re.search(r"(?:io\.Discard,|_,\s*_\s*=\s*io\.ReadAll\()\s*" + body, m[2])
            if discard or (
                    "return" in m[2] and not re.search(r"(?:\(|,)\s*" + body + r"\b", fn[:m.end()]) and
                    not re.search(r"(?:\(|,|return)\s*" + m[1] + r"\s*[,)]", m[2])):
                hits[fn.partition("{")[0], m[1], bool(discard)] += 1
    return hits


def check(base, head):
    def read(rev, path):
        return git("show", f"{rev}:{path}")

    markers = ".github/diff-approvals"
    approvals = read(base, markers).splitlines() if git("ls-tree", base, markers) else []
    failures = [json.dumps(item) for item in guides(base, head)]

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
            if path.startswith("cmd/gelt-btc-paper/") and name.endswith(".go") and re.search(rb"\bfloat64\b", line):
                flag("btc-float64")
            if re.search(rb"(?<![\w-])api\.alpaca\.markets\b", line, re.I):
                doc = path == "AGENTS.md" or (path.startswith("docs/") and name.endswith(".md"))
                if not ((doc or name.endswith("_test.go")) and b"Tier 3 (locked)" in line):
                    flag("live")
        if path.startswith(("pkg/broker/", "cmd/gelt-btc-paper/")) and name.endswith(".go") and not name.endswith("_test.go"):
            if dropped(read(head, path)) - dropped(read(base, path) if status == "M" else b""):
                flag("http-raw-error")
        if path.startswith(("pkg/server/", "pkg/notify/")) and name.endswith(".go") and not name.endswith("_test.go"):
            for line in patch.partition(b"\n@@")[2].split(b"\n"):
                if line.startswith(b"+") and re.search(rb"\bmoney\.Decimal\b", line):
                    flag("wire-decimal")
        if name.endswith(".go") and added_skip(read(head, path), patch):
            flag("skip")
    return sorted(set(failures))


if __name__ == "__main__":
    errors = check(*sys.argv[1:])
    for error in errors:
        print("diff guard rejected", error)
    sys.exit(bool(errors))
