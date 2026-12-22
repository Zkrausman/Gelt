"""Textual policy checks on a committed snapshot or one stdin test fixture."""
import json
import re
import sys
import tarfile

SECRET = re.compile(
    rb"(?:AKIA|ASIA)[A-Z0-9]{16}|gh[pousr]_[a-zA-Z0-9]{20,}|github_pat_[a-zA-Z0-9_]{20,}"
    rb"|sk-[a-zA-Z0-9_-]{20,}|-----BEGIN (?:[A-Z0-9]+ )?PRIVATE KEY-----"
    rb"|(?i:(?:api[_-]?key|access[_-]?key|token|password|secret)[\"']?\s*[:=]+\s*"
    rb"[\"'][a-z0-9_./+=-]{32,}[\"'])")
ORDER = re.compile(
    rb"(?i)\b(?:MethodPost|post)\b[\"']?\s*(?:[,\(]\s*)?"
    rb"(?:[\w.]+\s*\+\s*)?[\"'`]?([^\s\"'`]*?/v2/orders)\b")
ROUTE = b"/v2/orders"
PAPER = b"https://paper-api.alpaca.markets" + ROUTE


def inspect(name, raw):
    if SECRET.search(raw):
        yield "secret-pattern"
    # Match literal requests and direct method/path pairs. Only the existing
    # paper adapter may submit its relative route. BTC paper mock handlers
    # compare incoming request strings without submitting orders.
    for match in ORDER.finditer(raw):
        route = match[1]
        if route == PAPER:
            continue
        if route == ROUTE:
            if (name == "pkg/broker/alpaca_paper_order.go"
                    and match[0] == b'MethodPost, "' + ROUTE):
                continue
            if (name.startswith("cmd/gelt-btc-paper/") and name.endswith("_test.go")
                    and match[0] == b"POST " + ROUTE):
                continue
        yield "non-paper-order-post"
        break


def archive_files():
    with tarfile.open(fileobj=sys.stdin.buffer, mode="r|") as tree:
        for entry in tree:
            if entry.isfile():
                yield entry.name, tree.extractfile(entry).read()


def scan():
    if sys.argv[1:] == ["--fixture"]:
        files = [("fixture", sys.stdin.buffer.read())]
    elif sys.argv[1:] == ["--archive"]:
        files = archive_files()
    else:
        return 2
    failed = False
    for name, data in files:
        for rule in inspect(name, data):
            print(rule, json.dumps(name))
            failed = True
    return int(failed)


if __name__ == "__main__":
    sys.exit(scan())
