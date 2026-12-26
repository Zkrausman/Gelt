#!/usr/bin/env python3
"""Read a shadowfleet forward export and local Linux health indicators."""
import argparse
from contextlib import contextmanager
from datetime import date, datetime, timedelta, timezone
from datetime import datetime as Timestamp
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
    "gelt-shadow-barbell.service": "a41d97da3819e8c7a60d3d72c83967420ac8f1c377c15281cc748ec944b60e89",
    "gelt-shadow-barbell.timer": "b7d46da2fdd5a3473c95dbb59108e3da65f261975e36af1cced5e8f6ac58f7b5",
    "gelt-options-snapshot.service": "cc9a322e43a750f20a61ef68f5673a8f0bddd60f47e21675e2dda2589dba691e",
    "gelt-options-snapshot.timer": "c00f5748d93f6d3edb60144641f91416e0b6ca37067a5decc3c39e05269057c9",
    "gelt-shadow-cobalt.service": "42700135b09e65ff7ed9e63e76882aff0bb2b726644773dbc10ea8063f897995",
    "gelt-shadow-collect.service": "10ecd0c9e0d31cd7bedba20484d90041f204a1722c226935356c8b2dcd7a9b7d",
    "gelt-shadow-collect.timer": "086a5d4d5d49e91ede8dde17310cf67c176177b6f747cd815205a1bfab7d5baa",
    "gelt-shadow-etf.service": "6a93ffbc8d3ef1a6fd226f6d5470c3c10dcc0dddf3475944fd05e104bfc5e01c",
    "gelt-shadow-etf.timer": "1a91bd5729ca2d7117cd975bccf86d5f04e4fedfeef969d26bdd38e089ac8326",
    "gelt-shadow-forward.service": "dd83f60ec771781e69a962e5099dffb125895ca6405a68ff650e459ee66782e0",
}


def plain(path):
    if ".." in path.parts or any(p.is_symlink() for p in (*reversed(path.parents), path)):
        raise ValueError("unexpected link or traversal")
    return path


def same_publication(before, after):
    return (os.path.samestat(before, after) and before.st_ctime_ns == after.st_ctime_ns
            and before.st_size == after.st_size and before.st_uid == after.st_uid
            and before.st_mode == after.st_mode and before.st_nlink == after.st_nlink)


def bounded(path, limit, excluded=None, *, dir_fd=None, expected=None):
    if dir_fd is None:
        info = plain(path).stat()
    else:
        # Read a single entry relative to its pinned open directory.
        if path.name != str(path):
            raise ValueError("expected a single entry")
        info = os.stat(path, dir_fd=dir_fd, follow_symlinks=False)
    if excluded is not None and os.path.samestat(info, excluded):
        raise ValueError("reserved input")
    if expected is not None and not same_publication(expected, info):
        raise ValueError("publication changed before open")
    if not stat.S_ISREG(info.st_mode) or info.st_nlink != 1 or info.st_size > limit:
        raise ValueError("invalid input file")
    with open(path, "rb", opener=lambda name, flags: os.open(
            name, flags | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=dir_fd)) as stream:
        opened = os.fstat(stream.fileno())
        if not os.path.samestat(info, opened) or (
                expected is not None and not same_publication(expected, opened)):
            raise ValueError("input replaced")
        raw = stream.read(limit + 1)
    if len(raw) != info.st_size:
        raise ValueError("input changed")
    return raw


def pinned_unit(directory, name, pin):
    raw = bounded(directory / name, 4096)
    if hashlib.sha256(raw).hexdigest() != pin:
        return False
    if name != "gelt-shadow-cobalt.service":
        return True
    # Also guard the six explicit startup assignments independently of
    # future hash updates. No ambient environment or inferred sibling paths.
    settings = (
        ("ETF_FORWARD", "etf-forward/etf.forward.json"),
        ("OPTIONS_DIR", "options-snapshots"),
        ("ETF_LOWVOL", "etf-forward/etf.lowvol.forward.json"),
        ("BENCH_SUMMARY", "bench/cobalt.bench.json"),
        ("BARBELL_FORWARD", "barbell-forward/barbell.forward.json"),
        ("BARBELL_INVVOL", "barbell-forward/barbell.invvol.forward.json"),
    )
    flags = " ".join(f'"GELT_COBALT_{key}=%h/.local/state/gelt-shadow/{leaf}"'
                     for key, leaf in settings)
    command = (f"ExecStart=/usr/bin/env -i {flags} ./gelt-shadow-fleet -op serve-cobalt "
               "-addr 127.0.0.1:8090 -fleet state/forward/current/fleet.export.json "
               "-lifecycle state/forward/current/snapshot.json")
    return (raw.count(b"GELT_COBALT_") == len(settings) and raw.count(b"ExecStart=") == 1
            and command.encode() in raw.splitlines() and raw.count(b"[Install]") == 1
            and raw.count(b"WantedBy") == 1 and raw.endswith(b"\n[Install]\nWantedBy=default.target\n"))


def cobalt_report_path():
    # The unit pin fixes the literal %h path. Check only metadata for
    # existing components, stopping at the first missing component or link.
    report = Path.home() / ".local/state/gelt-shadow/etf-forward/etf.forward.json"
    if not report.is_absolute() or ".." in report.parts:
        return False
    try:
        for parent in reversed(report.parents):
            if not stat.S_ISDIR(parent.stat(follow_symlinks=False).st_mode):
                return False
    except FileNotFoundError:
        return True  # The ETF clock may not have published yet.
    for path in (report, report.with_name("etf.lowvol.forward.json")):
        try:
            info = path.stat(follow_symlinks=False)
        except FileNotFoundError:
            continue
        if not stat.S_ISREG(info.st_mode) or info.st_nlink != 1:
            return False
        if path != report:
            folder = path.parent.stat(follow_symlinks=False)
            if (info.st_uid != os.geteuid() or info.st_mode != (stat.S_IFREG | 0o600)
                    or folder.st_uid != os.geteuid() or folder.st_mode != (stat.S_IFDIR | 0o700)):
                return False
    return True


def options_metadata(folder):
    # Validate the caller's explicit shadow root under the service home.
    # Never resolve a link or inspect a child before checking its parent.
    home = Path.home()
    if (not home.is_absolute() or not folder.is_absolute() or ".." in folder.parts
            or home not in folder.parents or folder.name != "options-snapshots"):
        raise ValueError("unsafe options path")
    for parent in reversed(folder.parents):
        if not stat.S_ISDIR(parent.stat(follow_symlinks=False).st_mode):
            raise ValueError("unsafe options parent")
    info = folder.stat(follow_symlinks=False)
    if (not stat.S_ISDIR(info.st_mode) or stat.S_IMODE(info.st_mode) != 0o700
            or info.st_uid != os.geteuid()):
        raise ValueError("unsafe options directory")
    return info


def cobalt_options_path():
    # The collector can create its StateDirectory on the first tick.
    # Template preflight never enumerates or creates the inventory.
    try:
        options_metadata(Path.home() / ".local/state/gelt-shadow/options-snapshots")
    except FileNotFoundError:
        pass
    return True


def templates(directory):
    try:
        return ({p.name for p in plain(directory).iterdir()} == UNITS.keys()
                and all(pinned_unit(directory, name, pin) for name, pin in UNITS.items())
                and cobalt_report_path() and cobalt_options_path()
                and bench_check(Path.home() / ".local/state/gelt-shadow") is not False)
    except (OSError, ValueError, RuntimeError):
        return False


def decimal_number(token):
    if not re.fullmatch(r"-?[0-9]{1,18}\.[0-9]{1,18}", token):
        raise ValueError("invalid number")
    return Fraction(token)


def document(path, excluded=None):
    return json.loads(bounded(path, 16 << 20, excluded).decode("utf-8"), object_pairs_hook=unique,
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


def shadow_inputs(root, minimum, *, now=None, excluded=None):
    """Check a quiescent daily spine projection, without probing a socket."""
    checks = dict(disk_ok=False, books_conserved=False, cobalt_inputs=False, shadow_only=False)
    try:
        forward = plain(root / "state" / "forward")
        checks["disk_ok"] = shutil.disk_usage(forward).free >= minimum
        close = (now or datetime.now(timezone.utc)).replace(hour=0, minute=0, second=0, microsecond=0)
        opened = (close - timedelta(days=1)).strftime("%Y-%m-%dT00:00:00Z")
        stamp = close.strftime("%Y-%m-%dT00:00:00Z")
        # Forward publishes exactly one relative symlink. Open the known
        # generation directly and never follow a supplied link target.
        generation = f"close-{int(close.timestamp())}"
        link = forward / "current"
        if os.readlink(link) != generation:
            return checks
        folder = forward / generation
        data = document(folder / "fleet.export.json", excluded)
        snap = document(folder / "snapshot.json", excluded)
        routes = document(folder / "routes.json", excluded)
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


def etf_document(path, excluded=None):
    if ".gelt-brk150-paper" in path.absolute().parts:
        raise ValueError("restricted path")
    data = json.loads(bounded(path, 512 << 10, excluded).decode("utf-8"), object_pairs_hook=unique,
                      parse_int=etf_number, parse_float=etf_number, parse_constant=etf_number)
    books = data["books"]
    if not (data["schema"] == "gelt.etf.forward.v1" and data["tier3_locked"] is True
            and data["route"] == "ROUTE_SHADOW_ONLY" and isinstance(books, list)
            and books and all(etf_equity(book["equity"]) and etf_equity(book["spy_equity"])
                              for book in books)):
        raise ValueError("invalid forward summary")
    return data


INPUT_ERRORS = (OSError, ValueError, KeyError, TypeError, RecursionError, OverflowError)


def bench_metric(text):
    # Match Cobalt's benchmarkMetric strings, including recurring ratios.
    if (not isinstance(text, str) or len(text) > 512 or not re.fullmatch(
            r"-?(?:[0-9]+(?:[.][0-9]+)?|(?:0|[1-9][0-9]*)/[1-9][0-9]*)", text)):
        raise ValueError("invalid bench metric")
    return Fraction(text)


def bench_document(raw):
    doc = json.loads(raw.decode("utf-8"), object_pairs_hook=unique)
    fixed = dict(schema="gelt.cobalt.bench.v1", status="NOT_QUALIFIED",
                 route="ROUTE_SHADOW_ONLY", owner_btc_floor="0.000207247",
                 lead_id="f8dc7ebc", holdout_result="FAIL", bench_scope="Train+Val only",
                 bench="volcap + lowvol")
    if (not isinstance(doc, dict) or doc.keys() != fixed.keys() | {"tier3_locked", "evidence", "results"}
            or doc["tier3_locked"] is not True or doc["evidence"] not in ("published", "synthetic")
            or any(doc[k] != v for k, v in fixed.items())):
        return False
    rows = doc["results"]
    if not isinstance(rows, dict) or rows.keys() != {"lead", "batch17", "batch18", "batch20"}:
        return False
    for row in rows.values():
        if not isinstance(row, dict) or row.keys() != {"net_pct", "max_dd_pct"}:
            return False
        net, dd = bench_metric(row["net_pct"]), bench_metric(row["max_dd_pct"])
        # At two decimal places, 125 integer digits plus ".00" fit the
        # 128-byte wire limit. Reject a carry into a 126th digit.
        if not (-100 <= net < 10**125 - Fraction(1, 200) and 0 <= dd <= 100):
            return False
    return True


@contextmanager
def publication_directory(folder):
    # Resolve only the explicit path. A missing component is optional,
    # whereas a dangling symlink, traversal or wrong type is unsafe.
    if (folder.anchor != "/" or ".." in folder.parts or "SEALED-HOLDOUT-" in str(folder).upper()
            or any(p.lower() in (".gelt-brk150-paper", "gelt-datalake") for p in folder.parts)):
        raise ValueError("invalid publication path")
    flags = os.O_PATH | os.O_DIRECTORY | os.O_NOFOLLOW
    fd = os.open("/", flags)
    try:
        for part in folder.parts[1:]:
            child = os.open(part, flags, dir_fd=fd)
            os.close(fd)
            fd = child
        yield fd
    finally:
        os.close(fd)


@contextmanager
def bench_publication(root, name):
    with publication_directory(root / "bench") as fd:
        # Legacy homes may already have a nonprivate bench directory.
        # Probe only the fixed name without following links. Enforce the
        # private directory before opening any present publication.
        entry = os.stat(name, dir_fd=fd, follow_symlinks=False)
        info = os.fstat(fd)
        if info.st_uid != os.geteuid() or info.st_mode != (stat.S_IFDIR | 0o700):
            raise ValueError("unsafe bench directory")
        yield fd, entry


def bench_check(root, excluded=None):
    """Omit unpublished summaries. Once observed, disappearance is a failure."""
    name = Path("cobalt.bench.json")
    seen = False
    try:
        with bench_publication(root, name) as (fd, before):
            seen = True
            if (before.st_uid != os.geteuid() or before.st_mode != (stat.S_IFREG | 0o600)
                    or before.st_nlink != 1 or not 0 < before.st_size <= 64 << 10):
                return False
            raw = bounded(name, 64 << 10, excluded, dir_fd=fd, expected=before)
            with bench_publication(root, name) as (current, after):
                if (not os.path.samestat(os.fstat(fd), os.fstat(current))
                        or not same_publication(before, after)):
                    return False
        return bench_document(raw)
    except FileNotFoundError:
        return False if seen else None
    except INPUT_ERRORS:
        return False


def etf_forward(path):
    try:
        primary = etf_document(path)
        return etf_companion(path, primary, None) is not False
    except INPUT_ERRORS:
        return False


def env_metadata(path):
    # No open, resolution, parsing or diagnostics. Even a wrong-mode file
    # must stay excluded if it aliases one of the requested clock inputs.
    try:
        if not path.name or ".." in path.parts:
            raise ValueError("unsafe metadata path")
        for parent in reversed(path.parents):
            directory = parent.stat(follow_symlinks=False)
            if not stat.S_ISDIR(directory.st_mode):
                raise ValueError("unsafe metadata parent")
        info = path.stat(follow_symlinks=False)
        if not stat.S_ISREG(info.st_mode):
            raise ValueError("unsafe metadata file")
        return (stat.S_IMODE(directory.st_mode) == 0o700
                and stat.S_IMODE(info.st_mode) == 0o600 and info.st_nlink == 1), info
    except FileNotFoundError:
        # A genuinely absent file has no target to exclude.
        return False, None


def etf_balance(books):
    # The producer omits closing prices. Reconcile implied marks across
    # books holding the same symbol and the common SPY benchmark return.
    symbols = ("GLD", "QQQ", "SMH", "TLT", "XLE")
    expected = {(cap, fee) for cap in (225, 450) for fee in (5, 10, 15)}
    prices = {}
    if len(books) != len(expected) or len({book["target"] for book in books}) != 1:
        return False
    if len({book["latest_decision"] is None for book in books}) != 1:
        return False
    for book in books:
        cap, fee = book["sleeve"], book["bps"]
        expected.remove((cap, fee))
        equity = Fraction(book["equity"])
        spy = Fraction(book["spy_equity"])/cap
        if prices.setdefault("SPY", spy) != spy:
            return False
        d = book["latest_decision"]
        held = book["held"]
        if book["target"] not in ("", *symbols):
            return False
        if d is None:
            if held != "" or book["target"] or equity != cap or spy != 1:
                return False
            continue
        if held != d["held"] or book["target"] != d["target"]:
            return False
        values = [d[k] for k in ("cash", "shares", "fees", "sold_notional", "bought_notional")]
        if not all(type(v) is Fraction and v == 0 or etf_equity(v) for v in values):
            return False
        cash, shares, fees, sold, bought = map(Fraction, values)
        if (fees != (sold+bought)*fee/10000 or cash+bought+fees < sold
                or bought and (bought < 100 or bought*(1+fee/10000) > cap)):
            return False
        if held == "":
            if shares or cash != equity or bought:
                return False
        else:
            if held not in symbols or not shares or equity <= cash:
                return False
            price = (equity-cash)/shares
            if prices.setdefault(held, price) != price:
                return False
    return not expected


def paired_etf_books(primary, companion):
    """Reconcile the common session schedule and benchmark across both grids."""
    as_of = utc_stamp(primary["as_of"])
    marks, opens, schedule = {}, {}, set()
    for books in (primary["books"], companion["books"]):
        if not etf_balance(books):
            return False
        for b in books:
            cap, bps = b["sleeve"], b["bps"]
            if type(cap) is not Fraction or type(bps) is not Fraction:
                return False
            spy = Fraction(b["spy_equity"]) / cap
            if marks.setdefault("SPY", spy) != spy:
                return False
            d = b["latest_decision"]
            if d is None:
                schedule.add(None)
                continue
            signal = utc_stamp(d["signal_session"])
            execution = utc_stamp(d["execution_session"]) if "execution_session" in d else None
            schedule.add((d["signal_session"], d.get("execution_session")))
            if signal > as_of or (execution is not None and not signal < execution <= as_of):
                return False
            held = b["held"]
            cash, shares, bought, sold = (Fraction(d[k]) for k in
                                           ("cash", "shares", "bought_notional", "sold_notional"))
            if held:
                mark = (Fraction(b["equity"]) - cash) / shares
                if marks.setdefault(held, mark) != mark:
                    return False
            if execution is None:
                if bought or sold:
                    return False
                continue
            factor = 1 + bps / 10000
            if not held:
                if b["target"] and cash >= 100 * factor:
                    return False
            elif held != b["target"] or (sold and not bought):
                return False
            elif bought:
                price = bought / shares
                if (cash and bought * factor != cap) or opens.setdefault(held, price) != price:
                    return False
    return len(schedule) == 1


def utc_stamp(stamp):
    if not re.fullmatch(r"[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:[.][0-9]{1,9})?Z", stamp):
        raise ValueError("invalid UTC stamp")
    return Timestamp.fromisoformat(stamp[:-1]+"+00:00")


def etf_companion(path, primary, excluded):
    """None means absent on a legacy installation. Unsafe entries fail closed."""
    sibling = path.with_name("etf.lowvol.forward.json")
    try:
        try:
            info = plain(sibling).stat(follow_symlinks=False)
        except FileNotFoundError:
            return None
        parent = sibling.parent.stat(follow_symlinks=False)
        if (info.st_uid != os.geteuid() or info.st_mode != (stat.S_IFREG | 0o600)
                or parent.st_uid != os.geteuid() or parent.st_mode != (stat.S_IFDIR | 0o700)):
            return False
        fd = os.open(sibling.parent, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
        try:
            if not os.path.samestat(parent, os.fstat(fd)):
                return False
            raw = bounded(Path(sibling.name), 512 << 10, excluded, dir_fd=fd)
            if not os.path.samestat(info, os.stat(sibling.name, dir_fd=fd, follow_symlinks=False)):
                return False
        finally:
            os.close(fd)
        doc = json.loads(raw.decode("utf-8"), object_pairs_hook=unique,
                         parse_int=etf_number, parse_float=etf_number, parse_constant=etf_number)
        return bool(doc["schema"] == "gelt.etf.lowvol.forward.v1"
                    and doc["strategy"] == "macro6_lowvol_60" and doc["status"] == "NOT_QUALIFIED"
                    and doc["tier3_locked"] is True and doc["route"] == "ROUTE_SHADOW_ONLY"
                    and doc["calendar"] == primary["calendar"] == "NYSE-2025-2027-v1"
                    and doc["as_of"] == primary["as_of"]
                    and doc["tape_sha256"] == primary["tape_sha256"]
                    and re.fullmatch("[0-9a-f]{64}", doc["tape_sha256"])
                    and isinstance(doc["books"], list) and len(doc["books"]) == 6
                    and all(etf_equity(b["equity"]) and etf_equity(b["spy_equity"])
                            for b in doc["books"])
                    and paired_etf_books(primary, doc))
    except INPUT_ERRORS:
        return False


def good_friday(year):
    # Meeus/Jones/Butcher Gregorian computus, two days before Easter Sunday.
    a = year % 19
    b, c = divmod(year, 100)
    d, e = divmod(b, 4)
    g = (b - (b + 8) // 25 + 1) // 3
    h = (19*a + b - d - g + 15) % 30
    i, k = divmod(c, 4)
    offset = (32 + 2*e + 2*i - h - k) % 7
    correction = (a + 11*h + 22*offset) // 451
    month, day = divmod(h + offset - 7*correction + 114, 31)
    return date(year, month, day + 1) - timedelta(days=2)


def nyse_holiday(day):
    year, month, n = day.year, day.month, day.day

    def observed(m, d):
        holiday = date(year, m, d)
        return holiday + timedelta(days={5: -1, 6: 1}.get(holiday.weekday(), 0))

    # Saturday New Year's Day never closes the preceding year-end Friday.
    monday = day.weekday() == 0
    return (day == date(2025, 1, 9) or month == 1 and (n == 1 or monday and n == 2)
            or monday and 15 <= n <= 21 and (month == 2 or month == 1 and year >= 1998)
            or month in (3, 4) and day == good_friday(year)
            or monday and (month == 5 and n >= 25 or month == 9 and n <= 7)
            or month == 11 and day.weekday() == 3 and 22 <= n <= 28
            or year >= 2022 and day == observed(6, 19) or day in (observed(7, 4), observed(12, 25)))


def etf_report(path, now, excluded):
    try:
        try:
            plain(path).stat(follow_symlinks=False)
        except FileNotFoundError:
            return "pending_first_tick", None
        data = etf_document(path, excluded)
        published = utc_stamp(data["as_of"])
        if (data["calendar"] != "NYSE-2025-2027-v1" or published > now
                or not re.fullmatch("[0-9a-f]{64}", data["tape_sha256"])
                or not etf_balance(data["books"])):
            return "invalid", None
        due = now.replace(hour=22, minute=5, second=0, microsecond=0)
        while due > now or due.weekday() >= 5 or nyse_holiday(due.date()):
            due -= timedelta(days=1)
        status = "current" if published >= due else "stale"
        return status, etf_companion(path, data, excluded)
    except INPUT_ERRORS:
        return "invalid", None


def etf_clock(path, now, excluded):
    return etf_report(path, now, excluded)[0]


@contextmanager
def options_inventory(folder):
    directory = options_metadata(folder)
    fd = os.open(folder, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        if not os.path.samestat(directory, os.fstat(fd)):
            raise ValueError("options directory replaced")
        with os.scandir(fd) as entries:
            yield fd, entries
        if not os.path.samestat(directory, options_metadata(folder)):
            raise ValueError("options directory changed")
    finally:
        os.close(fd)


def options_clock(folder, excluded):
    # Same directory, per-record and aggregate limits as collect-options.
    total = count = 0
    try:
        with options_inventory(folder) as (fd, entries):
            for entry in entries:
                count += 1
                if count > 256 or not re.fullmatch(r"[0-9a-f]{64}[.]json", entry.name):
                    return False
                raw = bounded(Path(entry.name), min(8 << 20, (128 << 20)-total), excluded, dir_fd=fd)
                total += len(raw)
                if hashlib.sha256(raw).hexdigest()+".json" != entry.name:
                    return False
                record = json.loads(raw.decode("utf-8"), object_pairs_hook=unique,
                                    parse_float=decimal_number, parse_constant=decimal_number)
                if record["feed"] != "indicative":
                    return False
        return count > 0
    except INPUT_ERRORS + (RuntimeError,):
        return False


BARBELL_NAMES = ("barbell.forward.json", "barbell.invvol.forward.json")
BARBELL_FIELDS = """schema crypto_tape_sha256 etf_tape_sha256 strategy mode state as_of tier3_locked
route status equity reserve_cash etf_cap crypto_cap max_dd_pct breaker_trips etf_held crypto_held
bars_processed etf_bars_processed crypto_first_date etf_first_date""".split()
# NYSE-2025-2027-v1, internal/etfshadow/calendar.go. Early closes are still
# sessions at the exclusive midnight cutoff. Do not extrapolate the calendar.
CLOSED = frozenset("""
2025-01-01 2025-01-09 2025-01-20 2025-02-17 2025-04-18 2025-05-26 2025-06-19 2025-07-04
2025-09-01 2025-11-27 2025-12-25 2026-01-01 2026-01-19 2026-02-16 2026-04-03 2026-05-25
2026-06-19 2026-07-03 2026-09-07 2026-11-26 2026-12-25 2027-01-01 2027-01-18 2027-02-15
2027-03-26 2027-05-31 2027-06-18 2027-07-05 2027-09-06 2027-11-25 2027-12-24
""".split())


def private_bundle(folder, names, limit, excluded=None):
    """Pin every entry before the first read and recheck the entire set afterwards."""
    opened = False
    try:
        with publication_directory(folder) as fd:
            opened = True
            directory = os.fstat(fd)
            if directory.st_uid != os.geteuid() or directory.st_mode != stat.S_IFDIR | 0o700:
                raise ValueError("unsafe publication directory")
            entries = {}
            for name in names:
                try:
                    info = os.stat(name, dir_fd=fd, follow_symlinks=False)
                except FileNotFoundError:
                    continue
                if (info.st_uid != os.geteuid() or info.st_mode != stat.S_IFREG | 0o600
                        or info.st_nlink != 1 or not 0 < info.st_size <= limit
                        or excluded is not None and os.path.samestat(info, excluded)):
                    raise ValueError("unsafe publication")
                entries[name] = info
            if entries and len(entries) != len(names):
                raise ValueError("incomplete publication")
            data = [bounded(Path(name), limit, excluded, dir_fd=fd, expected=info)
                    for name, info in entries.items()]
            with publication_directory(folder) as current:
                for name, info in entries.items():
                    if not same_publication(info, os.stat(name, dir_fd=current, follow_symlinks=False)):
                        raise ValueError("publication changed")
                if not same_publication(directory, os.fstat(current)):
                    raise ValueError("publication directory changed")
            return data
    except FileNotFoundError:
        if opened:
            raise
        return []


def midnight(value):
    if not re.fullmatch(r"[0-9]{4}-[0-9]{2}-[0-9]{2}T00:00:00Z", value):
        raise ValueError("expected UTC midnight")
    return date.fromisoformat(value[:10])


def session(day):
    return day.weekday() < 5 and day.isoformat() not in CLOSED


def barbell_history(doc):
    cutoff, start, first = map(midnight, (doc["as_of"], doc["crypto_first_date"], doc["etf_first_date"]))
    n, m = doc["bars_processed"], doc["etf_bars_processed"]
    if (type(n) is not int or type(m) is not int or not 1 <= n <= 3650
            or not date(1970, 1, 1) < start or (cutoff-start).days != n
            or not date(2025, 1, 1) <= first < cutoff <= date(2028, 1, 1) or not session(first)
            or m != sum(session(first + timedelta(days=i)) for i in range((cutoff-first).days))
            or (doc["state"] == "warmup") != (n < 55 or m < 60)):
        raise ValueError("invalid barbell coverage")
    # Signals at the open need 121 prior ETF closes for LowVol and 56 days for Donchian.
    last_day = last_session = cutoff - timedelta(days=1)
    while not session(last_session):
        last_session -= timedelta(days=1)
    etf_ready = m >= 122 and (last_session - start).days >= 55
    crypto_ready = n >= 57 and m - int(session(last_day)) >= 60
    if (doc["etf_held"] and not etf_ready) or (doc["crypto_held"] and not crypto_ready):
        raise ValueError("holding before first eligible open")
    return etf_ready or crypto_ready


def wire_number(text, scale):
    if len(text) > 128 or not re.fullmatch(r"(?:0|[1-9][0-9]*)[.][0-9]{%d}" % scale, text):
        raise ValueError("invalid wire amount")
    return Fraction(text)


EPISODE_FIELDS = """peak_date trough_date recovery_date recovered peak_equity trough_equity
drawdown_pct peak_to_trough_sessions duration_sessions""".split()


def episode_value(value):
    # EpisodeValue emits shortest positive decimals or reduced, recurring ratios.
    if isinstance(value, dict) and list(value) == ["numerator", "denominator"]:
        n, d = value.values()
        if len(n) + len(d) + 1 > 4096 or not all(re.fullmatch("[1-9][0-9]*", s) for s in (n, d)):
            raise ValueError("invalid episode ratio")
        result = Fraction(int(n), int(d))
        divisor = result.denominator
        for factor in (2, 5):
            while divisor % factor == 0:
                divisor //= factor
        if divisor == 1 or result.denominator != int(d):
            raise ValueError("noncanonical episode ratio")
    elif isinstance(value, str) and len(value) <= 4096 and re.fullmatch(
            r"(?:0|[1-9][0-9]*)(?:[.][0-9]*[1-9])?", value):
        result = Fraction(value)
    else:
        raise ValueError("invalid episode value")
    if not 0 < result <= 17976931348623157 * 10**292:
        raise ValueError("episode value out of range")
    return result


def barbell_episodes(doc, dd, equity, could_trade):
    rows = doc["drawdown_episodes"]
    if not isinstance(rows, list) or (rows and not could_trade):
        raise ValueError("invalid episode list")
    earliest, cutoff = midnight(doc["crypto_first_date"]), midnight(doc["as_of"])
    high, worst = 500, Fraction(0)
    for i, row in enumerate(rows):
        if not isinstance(row, dict) or list(row) != EPISODE_FIELDS:
            raise ValueError("invalid episode fields")
        peak = date.fromisoformat(row["peak_date"])
        fall, duration = row["peak_to_trough_sessions"], row["duration_sessions"]
        if (peak.isoformat() != row["peak_date"] or not earliest <= peak < cutoff
                or type(fall) is not int or type(duration) is not int
                or not 1 <= fall <= duration < doc["bars_processed"]
                or row["trough_date"] != (peak + timedelta(days=fall)).isoformat()
                or type(row["recovered"]) is not bool):
            raise ValueError("invalid episode timeline")
        end = peak + timedelta(days=duration)
        if row["recovered"]:
            if duration == fall or end >= cutoff or row["recovery_date"] != end.isoformat():
                raise ValueError("invalid recovery")
        elif i != len(rows)-1 or row["recovery_date"] != "" or end + timedelta(days=1) != cutoff:
            raise ValueError("invalid open episode")
        h, low, depth = (episode_value(row[k]) for k in ("peak_equity", "trough_equity", "drawdown_pct"))
        if (h < high or not 50 <= low < h or (h-low)/h != depth
                or fall == duration and (low * 100 + Fraction(1, 2)) // 1 != equity * 100):
            raise ValueError("invalid episode accounting")
        earliest, high, worst = end, h, max(worst, depth)
    # Go rounds ties up. The latch uses exact depth since a $425 breach from any peak >= $500 implies >= 15%.
    if ((worst * 100_000_000 + Fraction(1, 2)) // 1 != dd * 1_000_000
            or bool(doc["breaker_trips"]) != (worst >= Fraction(3, 20))):
        raise ValueError("inconsistent maximum drawdown")


def barbell_document(raw, mode):
    doc = json.loads(raw.decode("utf-8"), object_pairs_hook=unique)
    strategy = "barbell500-volcap-lowvol" + ("-invvol" if mode == "invvol" else "")
    if (not isinstance(doc, dict) or list(doc) not in (BARBELL_FIELDS, BARBELL_FIELDS + ["drawdown_episodes"])
            or json.dumps(doc, separators=(",", ":")).encode() != raw
            or doc["schema"] != "gelt.barbell.forward.v1" or doc["mode"] != mode
            or doc["strategy"] != strategy or doc["tier3_locked"] is not True
            or doc["status"] != "NOT_QUALIFIED" or doc["route"] != "ROUTE_SHADOW_ONLY"
            or not all(re.fullmatch("[0-9a-f]{64}", doc[k]) for k in ("etf_tape_sha256", "crypto_tape_sha256"))
            or doc["etf_held"] not in ("", "GLD", "QQQ", "SMH", "TLT", "XLE")
            or doc["crypto_held"] not in ("", "BTC/USD", "ETH/USD")):
        raise ValueError("invalid barbell receipt")
    could_trade = barbell_history(doc)
    equity, reserve, etf, crypto = (wire_number(doc[k], 2) for k in
                                    ("equity", "reserve_cash", "etf_cap", "crypto_cap"))
    dd, state, trips = wire_number(doc["max_dd_pct"], 6), doc["state"], doc["breaker_trips"]
    half_cent, half_ulp = Fraction("0.005"), Fraction("0.0000005")
    if (reserve != 50 or equity < reserve or etf + crypto != 450 or min(etf, crypto) < 150
            or mode == "fixed" and etf != 225 or dd > 100
            or equity + half_cent < 500 - 5 * (dd + half_ulp)
            or state not in ("warmup", "active", "breaker_halted")
            or type(trips) is not int or trips != int(state == "breaker_halted")
            or not trips and (equity + half_cent <= 425 or dd - half_ulp >= 15)
            or trips and equity - half_cent > 425 and dd + half_ulp < 15
            or not could_trade and (equity != 500 or dd or etf != 225)):
        raise ValueError("inconsistent barbell accounting")
    if "drawdown_episodes" in doc:
        barbell_episodes(doc, dd, equity, could_trade)
    elif bool(trips) != (dd >= 15) or not trips and equity <= 425:
        raise ValueError("inconsistent legacy barbell breaker")
    return doc


def barbell_report(root, now, excluded=None, inputs=None):
    try:
        # Match the producer's forwardLimit for lossless episode histories.
        rows = private_bundle(root / "barbell-forward", BARBELL_NAMES, 512 << 10, excluded)
        if not rows:
            return "unavailable", {}
        fixed, inverse = (barbell_document(raw, mode) for raw, mode in zip(rows, ("fixed", "invvol")))
        shared = ("as_of", "crypto_tape_sha256", "etf_tape_sha256", "crypto_first_date",
                  "etf_first_date", "bars_processed", "etf_bars_processed")
        if any(fixed[k] != inverse[k] for k in shared):
            raise ValueError("mixed barbell generations")
        if inputs and inputs != (fixed["etf_tape_sha256"], fixed["crypto_tape_sha256"]):
            raise ValueError("barbell inputs changed")
        cutoff = midnight(fixed["as_of"])
        if cutoff > now.date():
            raise ValueError("future barbell cutoff")
        status = "current" if cutoff == now.date() else "stale"
        return status, {doc["mode"]: doc["state"] for doc in (fixed, inverse)}
    except INPUT_ERRORS:
        return "invalid", {}


def barbell_inputs(root, now):
    """Select the published ETF snapshot, never the newest directory entry."""
    ledger, = private_bundle(root / "etf-forward", ("etf.forward.json",), 512 << 10)
    etf = json.loads(ledger.decode("utf-8"), object_pairs_hook=unique)
    pin = etf["tape_sha256"]
    crypto, = private_bundle(root / "tape", ("bars.json",), 16 << 20)
    frames = json.loads(crypto.decode("utf-8"), object_pairs_hook=unique)
    if (etf["schema"] != "gelt.etf.forward.v1" or etf["calendar"] != "NYSE-2025-2027-v1"
            or etf["tier3_locked"] is not True or etf["route"] != "ROUTE_SHADOW_ONLY"
            or not re.fullmatch("[0-9a-f]{64}", pin) or not isinstance(frames, list) or not frames
            or midnight(frames[-1]["as_of"]) != now.date()
            or utc_stamp(etf["as_of"]).date() >= now.date()):
        raise ValueError("barbell inputs not aligned")
    # The compiled replay validates the snapshot digest, both complete tapes,
    # required exchange sessions and continuity with each prior publication.
    return pin, hashlib.sha256(crypto).hexdigest()


def all_clocks(root, env, minimum):
    now = datetime.now(timezone.utc)
    try:
        if ".gelt-brk150-paper" in root.absolute().parts or ".gelt-brk150-paper" in env.absolute().parts:
            raise ValueError("restricted path")
        permissions, excluded = env_metadata(env)
    except (OSError, ValueError):
        # A link may designate any clock input. Never resolve it or open
        # clock files when we cannot identify the protected target.
        return {"checks": dict.fromkeys(("disk_ok", "books_conserved", "cobalt_inputs",
                                         "shadow_only", "etf_forward", "options_snapshots",
                                         "env_permissions"), False), "etf_status": "invalid",
                "etf_lowvol_status": "unavailable", "barbell_status": "invalid", "barbell_states": {}}
    checks = shadow_inputs(root, minimum, now=now, excluded=excluded)
    status, companion = etf_report(root / "etf-forward/etf.forward.json", now, excluded)
    if companion is not None:
        checks["etf_lowvol"] = companion
    bench = bench_check(root, excluded)
    if bench is not None:
        checks["cobalt_bench"] = bench
    barbell, states = barbell_report(root, now, excluded)
    if barbell != "unavailable":
        checks["barbell_forward"] = barbell == "current"
    checks.update(etf_forward=status == "current",
                  options_snapshots=options_clock(root / "options-snapshots", excluded),
                  env_permissions=permissions)
    return {"checks": checks, "etf_status": status, "barbell_status": barbell, "barbell_states": states,
            "etf_lowvol_status": status if companion else "unavailable"}


def main():
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--export", type=Path)
    mode.add_argument("--templates", type=Path)
    mode.add_argument("--shadow-root", type=Path)
    mode.add_argument("--etf-forward", type=Path)
    mode.add_argument("--barbell-inputs", type=Path, metavar="SHADOW_ROOT", help="print the selected ETF digest")
    mode.add_argument("--barbell-published", type=Path, metavar="SHADOW_ROOT", help="verify both results against inputs")
    mode.add_argument("--all-clocks", type=Path, metavar="SHADOW_ROOT",
                      help="check crypto, ETF, barbell, indicative snapshots and env permissions")
    parser.add_argument("--env-file", type=Path,
                        help="stat only (default ~/.config/gelt-shadow/marketdata.env)")
    parser.add_argument("--pid-file", type=Path)
    parser.add_argument("--min-free-bytes", type=int, default=1 << 30)
    args = parser.parse_args()
    if args.min_free_bytes < 0:
        parser.error("negative free space threshold")
    if bool(args.export) != bool(args.pid_file):
        parser.error("--export and --pid-file must be supplied together")
    if args.env_file and not args.all_clocks:
        parser.error("--env-file requires --all-clocks")
    if args.barbell_inputs or args.barbell_published:
        root = args.barbell_inputs or args.barbell_published
        now = datetime.now(timezone.utc)
        try:
            inputs = barbell_inputs(root, now)
        except INPUT_ERRORS:
            return 1
        if args.barbell_inputs:
            print(inputs[0])
            return 0
        return int(barbell_report(root, now, inputs=inputs)[0] != "current")
    if args.all_clocks:
        env = args.env_file or Path.home() / ".config/gelt-shadow/marketdata.env"
        result = all_clocks(args.all_clocks, env, args.min_free_bytes)
    elif args.templates:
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
