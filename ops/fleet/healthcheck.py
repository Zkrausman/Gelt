#!/usr/bin/env python3
"""Read a shadowfleet forward export and local Linux health indicators."""
import argparse
from datetime import datetime, timedelta, timezone
from fractions import Fraction
import json
from pathlib import Path
import re
import shutil
import stat
import sys


def read_file(path):
    if any(p.is_symlink() for p in (path, *path.parents)) or not stat.S_ISREG(path.stat().st_mode):
        raise ValueError("expected regular file")
    return path.read_text(encoding="utf-8")


def unique(pairs):
    result = dict(pairs)
    if len(result) != len(pairs):
        raise ValueError("duplicate key")
    return result


def amount(obj, key):
    raw = obj[key]
    if not re.fullmatch(r"-?[0-9]{1,512}(/[1-9][0-9]{0,511})?", raw):
        raise ValueError("invalid rational")
    return Fraction(raw)


def conserved(book):
    initial = equity = 0
    legs = book["Legs"]
    if not isinstance(legs, list) or not 1 <= len(legs) <= 2:
        return False
    for leg in legs:
        seed, cash, qty, basis, realized, unrealized, mark = (
            amount(leg, k) for k in ("Initial", "Cash", "Qty", "Basis", "Realized", "Unrealized", "Mark")
        )
        value = cash + qty * mark
        if (min(cash, qty, basis) < 0 or min(seed, mark) <= 0
                or cash + basis != seed + realized or value != seed + realized + unrealized):
            return False
        initial += seed
        equity += value
    return (initial == amount(book, "Initial")
            and equity == amount(book, "Equity") <= amount(book, "Peak"))


def probe(args):
    checks = dict(feed_fresh=False, books_conserved=False, disk_ok=False, pid_alive=False)
    result = {"checks": checks}
    try:
        usage = shutil.disk_usage(args.export.parent)
        result["free_bytes"] = usage.free
        checks["disk_ok"] = usage.free >= args.min_free_bytes
    except OSError:
        pass
    try:
        pid = read_file(args.pid_file).strip()
        if re.fullmatch("[1-9][0-9]{0,8}", pid):
            state = (Path("/proc") / pid / "stat").read_text(encoding="latin1").rsplit(")", 1)[1].split()[0]
            checks["pid_alive"] = state in ("R", "S", "D", "I")
    except (OSError, ValueError, IndexError):
        pass
    try:
        data = json.loads(read_file(args.export), object_pairs_hook=unique)
        books = data["Fleet"]
        if (data["Schema"] != "gelt.shadowfleet.forward.v1" or data["mode"] != "live-forward"
                or not isinstance(books, list) or not 1 <= len(books) <= 64):
            return result
        ids = {b["strategy_id"] for b in books}
        if len(ids) != len(books) or not all(re.fullmatch("[a-z][a-z0-9_-]{0,63}", i) for i in ids):
            return result
        expected = (datetime.now(timezone.utc).date() - timedelta(days=1)).isoformat() + "T00:00:00Z"
        result["expected_bar_ts"] = expected
        checks["feed_fresh"] = data["expected_bar_ts"] == expected and all(
            b["mode"] == "live-forward" and b["Freshness"] == "current"
            and b["bar_ts"] == expected and type(b["Bars"]) is int and b["Bars"] > 0
            for b in books)
        checks["books_conserved"] = all(conserved(b) for b in books)
    except (OSError, ValueError, KeyError, TypeError, RecursionError):
        pass
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--export", required=True, type=Path)
    parser.add_argument("--pid-file", required=True, type=Path)
    parser.add_argument("--min-free-bytes", type=int, default=1 << 30)
    args = parser.parse_args()
    if args.min_free_bytes < 0:
        parser.error("negative free space threshold")
    result = probe(args)
    result["healthy"] = all(result["checks"].values())
    print(json.dumps(result, sort_keys=True))
    return 0 if result["healthy"] else 1


if __name__ == "__main__":
    sys.exit(main())
