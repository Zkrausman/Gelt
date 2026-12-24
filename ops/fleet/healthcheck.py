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
    "gelt-options-snapshot.service": "cc9a322e43a750f20a61ef68f5673a8f0bddd60f47e21675e2dda2589dba691e",
    "gelt-options-snapshot.timer": "c00f5748d93f6d3edb60144641f91416e0b6ca37067a5decc3c39e05269057c9",
    "gelt-shadow-cobalt.service": "44f12799626b2160a7562bc9b6632ab156b145893f0e5122282f3ca6df9c4876",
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
    # Also guard the four explicit startup assignments independently of
    # future hash updates. No ambient environment or inferred sibling paths.
    settings = (
        ("ETF_FORWARD", "etf-forward/etf.forward.json"),
        ("OPTIONS_DIR", "options-snapshots"),
        ("ETF_LOWVOL", "etf-forward/etf.lowvol.forward.json"),
        ("BENCH_SUMMARY", "bench/cobalt.bench.json"),
    )
    flags = " ".join(f'"GELT_COBALT_{key}=%h/.local/state/gelt-shadow/{leaf}"'
                     for key, leaf in settings)
    prefix = f"ExecStart=/usr/bin/env -i {flags} ./gelt-shadow-fleet -op serve-cobalt "
    return raw.count(b"GELT_COBALT_") == len(settings) and any(
        line.startswith(prefix.encode()) for line in raw.splitlines())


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
def bench_publication(root, name):
    # Resolve only the explicit path. A missing component is optional,
    # whereas a dangling symlink, traversal or wrong type is unsafe.
    folder = root / "bench"
    if (folder.anchor != "/" or ".." in folder.parts or "SEALED-HOLDOUT-" in str(folder).upper()
            or any(p.lower() in (".gelt-brk150-paper", "gelt-datalake") for p in folder.parts)):
        raise ValueError("invalid bench path")
    flags = os.O_PATH | os.O_DIRECTORY | os.O_NOFOLLOW
    fd = os.open("/", flags)
    try:
        for part in folder.parts[1:]:
            child = os.open(part, flags, dir_fd=fd)
            os.close(fd)
            fd = child
        # Legacy homes may already have a nonprivate bench directory.
        # Probe only the fixed name without following links. Enforce the
        # private directory before opening any present publication.
        entry = os.stat(name, dir_fd=fd, follow_symlinks=False)
        info = os.fstat(fd)
        if info.st_uid != os.geteuid() or info.st_mode != (stat.S_IFDIR | 0o700):
            raise ValueError("unsafe bench directory")
        yield fd, entry
    finally:
        os.close(fd)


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
        while due > now or due.weekday() >= 5:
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
                "etf_lowvol_status": "unavailable"}
    checks = shadow_inputs(root, minimum, now=now, excluded=excluded)
    status, companion = etf_report(root / "etf-forward/etf.forward.json", now, excluded)
    if companion is not None:
        checks["etf_lowvol"] = companion
    bench = bench_check(root, excluded)
    if bench is not None:
        checks["cobalt_bench"] = bench
    checks.update(etf_forward=status == "current",
                  options_snapshots=options_clock(root / "options-snapshots", excluded),
                  env_permissions=permissions)
    return {"checks": checks, "etf_status": status,
            "etf_lowvol_status": status if companion else "unavailable"}


def main():
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--export", type=Path)
    mode.add_argument("--templates", type=Path)
    mode.add_argument("--shadow-root", type=Path)
    mode.add_argument("--etf-forward", type=Path)
    mode.add_argument("--all-clocks", type=Path, metavar="SHADOW_ROOT",
                      help="check crypto, ETF, indicative snapshots and env permissions")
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
