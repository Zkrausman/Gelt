"""Check a committed Linux Git diff. Run from the repository root."""
from collections import Counter
from datetime import datetime, timedelta, timezone
import io
import json
import os
import posixpath
import re
import subprocess
import sys
import tarfile
import tempfile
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


# Active Linux commands, including the two explicitly tagged tools. Listing
# their dependencies never runs a command or imports test-only dependencies.
ALLOWED_CMDS = (
    "gelt-attended", "gelt-books-fixture", "gelt-btc-paper", "gelt-execsim",
    "gelt-lifecycle", "gelt-openai-costs", "gelt-qualify", "gelt-shadow-fleet",
)
DEBT = "testdata/wiring_debt.txt"


def wiring_islands(rev):
    # PR checkout can be a merge ref. Each graph must resolve its own
    # committed module files, local replacements and source dependencies.
    with tempfile.TemporaryDirectory() as root:
        archive = git("archive", "--format=tar", rev)
        with tarfile.open(fileobj=io.BytesIO(archive)) as tree:
            tree.extractall(root, filter="data")

        def packages(*args):
            return set(subprocess.check_output(
                ["go", "list", "-mod=readonly", "-buildvcs=false",
                 "-tags=gelt_btc_paper,gelt_openai_costs", *args],
                env=dict(os.environ, GOWORK="off", GOFLAGS=""), cwd=root,
                text=True).splitlines())

        roots = ["./cmd/" + name for name in ALLOWED_CMDS]
        commands = packages("-f", "{{.Name}} {{.ImportPath}}", *roots)
        expected = {"main gelt/cmd/" + name for name in ALLOWED_CMDS}
        if commands != expected:
            raise ValueError(f"wiring-entrypoints: {sorted(commands ^ expected)}")
        return packages("./internal/...", "./pkg/...") - packages("-deps", *roots)


def wiring(base, head):
    def exists(rev, path):
        return bool(git("ls-tree", rev, path))

    base = git("merge-base", base, head).decode().strip()
    # The generic guard fixtures are independent miniature non-Gelt modules.
    if not any(exists(rev, "cmd/gelt-shadow-fleet") or exists(rev, DEBT)
               for rev in (base, head)):
        return

    def debt(rev):
        lines = git("show", f"{rev}:{DEBT}").decode().splitlines()
        return [s for line in lines if (s := line.partition("#")[0].strip())]

    graphs = {}
    for label, rev in (("base", base), ("head", head)):
        try:
            graphs[label] = wiring_islands(rev)
        except (OSError, ValueError, tarfile.TarError, subprocess.CalledProcessError) as error:
            yield "wiring-graph-error", label, rev, str(error)
            return
        if label == "base":
            for name in sorted(graphs["base"]):
                print("wiring-base-island", base, name)

    # A manifest entry can never excuse a newly disconnected package.
    islands = graphs["head"]
    new = islands - graphs["base"]
    print(f"wiring-islands base={len(graphs['base'])} head={len(islands)} new={len(new)}")
    for name in sorted(new):
        yield "wiring-unreachable", name
    if not exists(head, DEBT):
        yield "wiring-debt-missing", DEBT
        return
    entries = debt(head)
    listed = set(entries)
    if len(entries) > 3:
        yield "wiring-debt-cap", len(entries)
    if len(listed) != len(entries):
        yield "wiring-debt-duplicate", DEBT
    if exists(base, DEBT):
        for name in sorted(listed - set(debt(base))):
            yield "wiring-debt-increase", name
    for name in sorted(listed - islands):
        yield "wiring-stale-debt", name


def test_kind(path):
    name = PurePosixPath(path).name
    if name.endswith("_test.go"):
        return "go"
    if name.endswith("_test.py") or (name.startswith("test_") and name.endswith(".py")):
        return "python"
    match = re.search(r"\.(?:test|spec)\.(.+)\Z", name)
    return "suite:" + match[1] if match else None


# Match Go 1.26 go/build.goodOSArchFile and internal/syslist, including
# historical targets that "go tool dist list" no longer lists.
GO_OS = set("aix android darwin dragonfly freebsd hurd illumos ios js linux nacl "
            "netbsd openbsd plan9 solaris wasip1 windows zos".split())
GO_ARCH = set("386 amd64 amd64p32 arm armbe arm64 arm64be loong64 mips mipsle "
              "mips64 mips64le mips64p32 mips64p32le ppc ppc64 ppc64le riscv "
              "riscv64 s390 s390x sparc sparc64 wasm".split())


def go_platform(path):
    fields = PurePosixPath(path).name.partition(".")[0].split("_")[1:]
    if fields and fields[-1] == "test":
        fields.pop()
    arch = fields.pop() if fields and fields[-1] in GO_ARCH else None
    system = fields[-1] if fields and fields[-1] in GO_OS else None
    return system, arch


def intact_test_moves(changes):
    # Pair only unique deletions and additions of the very same Git blob.
    # Keep both raw entries for destination checks.
    deleted = Counter(old for _, _, old, _, status, _ in changes if status == "D")
    added = {}
    for _, mode, _, blob, status, path in changes:
        if status == "A":
            added[blob] = None if blob in added else (mode, path)

    for mode, _, blob, _, status, path in changes:
        if status != "D" or deleted[blob] != 1 or not added.get(blob):
            continue
        new_mode, dest = added[blob]
        kind = test_kind(path)
        if not kind or kind != test_kind(dest) or mode != new_mode or mode not in ("100644", "100755"):
            continue
        parts = PurePosixPath(dest).parts
        if any(part.startswith(".") for part in parts):
            continue
        if kind == "go" and any(part.startswith("_") or part in ("vendor", "testdata") for part in parts):
            continue
        if kind == "go" and go_platform(path) != go_platform(dest):
            continue
        yield path, dest


def check(base, head):
    def read(rev, path):
        return git("show", f"{rev}:{path}")

    markers = ".github/diff-approvals"
    approvals = read(base, markers).splitlines() if git("ls-tree", base, markers) else []
    failures = [json.dumps(item) for item in guides(base, head)]
    failures.extend(json.dumps(item) for item in wiring(base, head))

    def flag(rule, detail=""):
        marker = json.dumps([rule, path, old, new, detail])
        if rule == "live" or marker.encode() not in approvals:
            failures.append(marker)

    raw = git("diff", "--raw", "--no-abbrev", "--no-renames", "-z", base, head)
    entries = iter(raw.rstrip(b"\0").split(b"\0") if raw else [])
    changes = [(*info.decode().removeprefix(":").split(), next(entries).decode()) for info in entries]
    pairs = list(intact_test_moves(changes))
    moved_src = {p for p, _ in pairs}
    moved_dest = {d for _, d in pairs}
    for before, after, old, new, status, path in changes:
        name = PurePosixPath(path).name
        if test_kind(path) and status in ("D", "T") and path not in moved_src:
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
        intact_go_test = name.endswith("_test.go") and path in moved_dest
        if name.endswith(".go") and not intact_go_test and added_skip(read(head, path), patch):
            flag("skip")
    return sorted(set(failures))


if __name__ == "__main__":
    errors = check(*sys.argv[1:])
    for error in errors:
        print("diff guard rejected", error)
    sys.exit(bool(errors))
