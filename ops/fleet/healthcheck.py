#!/usr/bin/env python3
"""Read a shadowfleet forward export and local Linux health indicators."""
import argparse
from datetime import date, datetime, timedelta, timezone
from fractions import Fraction
import hashlib
import json
import os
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


# Pin complete unit bytes, including ordering, command prefixes and resets.
# Checking individual directives alone misses appended ExecStartPre commands.
UNITS = {
    "gelt-options-snapshot.service": "cc9a322e43a750f20a61ef68f5673a8f0bddd60f47e21675e2dda2589dba691e",
    "gelt-options-snapshot.timer": "c00f5748d93f6d3edb60144641f91416e0b6ca37067a5decc3c39e05269057c9",
    "gelt-shadow-cobalt.service": "37580ac81f468a07505520384e1caedf9196862d340d6d66b77b95a9b60fc0dd",
    "gelt-shadow-collect.service": "10ecd0c9e0d31cd7bedba20484d90041f204a1722c226935356c8b2dcd7a9b7d",
    "gelt-shadow-collect.timer": "086a5d4d5d49e91ede8dde17310cf67c176177b6f747cd815205a1bfab7d5baa",
    "gelt-shadow-etf.service": "3bbb5aae077fed4e007d2567df5873ced4dc6f34cc5e52b702c11b67cf35d1c4",
    "gelt-shadow-etf.timer": "1a91bd5729ca2d7117cd975bccf86d5f04e4fedfeef969d26bdd38e089ac8326",
    "gelt-shadow-forward.service": "dd83f60ec771781e69a962e5099dffb125895ca6405a68ff650e459ee66782e0",
}


def plain(path):
    if ".." in path.parts or any(p.is_symlink() for p in (*reversed(path.parents), path)):
        raise ValueError("unexpected link or traversal")
    return path


def bounded(path, limit):
    info = plain(path).stat()
    if not stat.S_ISREG(info.st_mode) or info.st_nlink != 1 or info.st_size > limit:
        raise ValueError("invalid input file")
    with path.open("rb") as stream:
        raw = stream.read(limit + 1)
    if len(raw) != info.st_size:
        raise ValueError("input changed")
    return raw


def templates(directory):
    try:
        return ({p.name for p in plain(directory).iterdir()} == UNITS.keys()
                and all(hashlib.sha256(bounded(directory / name, 4096)).hexdigest() == pin
                        for name, pin in UNITS.items()))
    except (OSError, ValueError):
        return False


def decimal_number(token):
    if not re.fullmatch(r"-?[0-9]{1,18}\.[0-9]{1,18}", token):
        raise ValueError("invalid number")
    return Fraction(token)


def document(path):
    return json.loads(bounded(path, 16 << 20).decode("utf-8"), object_pairs_hook=unique,
                      parse_float=decimal_number, parse_constant=decimal_number)


def current_receipts(receipts, ids, stamp):
    if not isinstance(receipts, list) or not len(ids) <= len(receipts) <= 20:
        return False
    today = []
    for receipt in receipts:
        ts = receipt["ts_utc"]
        if (not re.fullmatch(r"[0-9]{4}-[0-9]{2}-[0-9]{2}T00:00:00Z", ts)
                or date.fromisoformat(ts[:10]) > date.fromisoformat(stamp[:10])
                or receipt["strategy_id"] not in ids
                or receipt["from_stage"] != "shadow_active" or receipt["to_stage"] != "shadow_active"):
            return False
        if ts == stamp:
            today.append(receipt["strategy_id"])
    return len(today) == len(ids) and set(today) == ids


def shadow_inputs(root, minimum):
    """Check a quiescent daily spine projection, without probing a socket."""
    checks = dict(disk_ok=False, books_conserved=False, cobalt_inputs=False, shadow_only=False)
    try:
        forward = plain(root / "state" / "forward")
        checks["disk_ok"] = shutil.disk_usage(forward).free >= minimum
        close = datetime.now(timezone.utc).replace(hour=0, minute=0, second=0, microsecond=0)
        opened = (close - timedelta(days=1)).strftime("%Y-%m-%dT00:00:00Z")
        stamp = close.strftime("%Y-%m-%dT00:00:00Z")
        # Forward publishes exactly one relative symlink. Open the known
        # generation directly and never follow a supplied link target.
        generation = f"close-{int(close.timestamp())}"
        link = forward / "current"
        if os.readlink(link) != generation:
            return checks
        folder = forward / generation
        data = document(folder / "fleet.export.json")
        snap = document(folder / "snapshot.json")
        routes = document(folder / "routes.json")
        books = data["Fleet"]
        if (data["Schema"] != "gelt.synthetic.replay.v1" or data["Source"]["Mode"] != "replay"
                or not isinstance(books, list) or not 1 <= len(books) <= 16):
            return checks
        ids = {b["strategy_id"] for b in books}
        if len(ids) != len(books) or not all(re.fullmatch("[a-z][a-z0-9_-]{0,63}", i) for i in ids):
            return checks
        checks["books_conserved"] = all(conserved(b) for b in books)
        receipts = snap["recent_receipts"]
        checks["cobalt_inputs"] = (
            all(b["mode"] == "replay" and b["Freshness"] == "current" and b["bar_ts"] == opened
                and type(b["Bars"]) is int and b["Bars"] > 0 and amount(b, "Drawdown") >= 0
                and all(re.fullmatch("(BTC|ETH|SOL|AVAX|LINK|LTC)/USD", leg["Symbol"])
                        and isinstance(leg["Regime"], str) for leg in b["Legs"]) for b in books)
            and snap["schema"] == "gelt.lifecycle.snapshot.v1" and snap["mode"] == "replay"
            and snap["generated_at"] == stamp and snap["tier3_locked"] is True
            and snap["allocations"] == {} and type(snap["cash_reserve"]) is int and snap["cash_reserve"] == 1
            and current_receipts(receipts, ids, stamp))
        floor = Fraction("0.000207247")
        checks["shadow_only"] = (
            snap["stages"] == dict.fromkeys(ids, "shadow_active")
            and routes["schema"] == "gelt.simulated.routes.v1" and routes["tier3_locked"] is True
            and "mock_paper" not in routes and routes["owner_btc_floor"] == floor
            and type(routes["inventory"]["BTC"]) in (int, Fraction) and routes["inventory"]["BTC"] >= floor
            and routes["sleeves"].keys() == ids
            and all(s["route"] == "ROUTE_SHADOW_ONLY" for s in routes["sleeves"].values())
            and os.readlink(link) == generation)
    except (OSError, ValueError, KeyError, TypeError, AttributeError, RecursionError):
        pass
    return checks


def etf_number(token):
    # Preserve the producer's finite decimal lexeme without binary rounding.
    if len(token) > 4096 or not re.fullmatch(r"-?[0-9]+(?:[.][0-9]+)?", token):
        raise ValueError("invalid ETF number")
    return Fraction(token)


def etf_equity(value):
    if type(value) is Fraction:
        return value > 0
    if (not isinstance(value, str) or len(value) > 4096
            or not re.fullmatch(r"[1-9][0-9]*/[1-9][0-9]*", value)):
        return False
    ratio = Fraction(value)
    # money.Decimal emits a quoted reduced fraction only for recurring values.
    denominator = ratio.denominator
    for factor in (2, 5):
        while denominator % factor == 0:
            denominator //= factor
    return denominator != 1 and str(ratio) == value


def etf_forward(path):
    try:
        if ".gelt-brk150-paper" in path.absolute().parts:
            return False
        data = json.loads(bounded(path, 512 << 10).decode("utf-8"), object_pairs_hook=unique,
                          parse_int=etf_number, parse_float=etf_number, parse_constant=etf_number)
        books = data["books"]
        return (data["schema"] == "gelt.etf.forward.v1" and data["tier3_locked"] is True
                and data["route"] == "ROUTE_SHADOW_ONLY" and isinstance(books, list)
                and bool(books) and all(etf_equity(book["equity"]) and etf_equity(book["spy_equity"])
                                        for book in books))
    except (OSError, ValueError, KeyError, TypeError, RecursionError):
        return False


def main():
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--export", type=Path)
    mode.add_argument("--templates", type=Path)
    mode.add_argument("--shadow-root", type=Path)
    mode.add_argument("--etf-forward", type=Path)
    parser.add_argument("--pid-file", type=Path)
    parser.add_argument("--min-free-bytes", type=int, default=1 << 30)
    args = parser.parse_args()
    if args.min_free_bytes < 0:
        parser.error("negative free space threshold")
    if bool(args.export) != bool(args.pid_file):
        parser.error("--export and --pid-file must be supplied together")
    if args.templates:
        result = {"checks": {"templates": templates(args.templates)}}
    elif args.etf_forward:
        result = {"checks": {"etf_forward": etf_forward(args.etf_forward)}}
    elif args.shadow_root:
        result = {"checks": shadow_inputs(args.shadow_root, args.min_free_bytes)}
    else:
        result = probe(args)
    result["healthy"] = all(result["checks"].values())
    print(json.dumps(result, sort_keys=True))
    return 0 if result["healthy"] else 1


if __name__ == "__main__":
    sys.exit(main())
