#!/usr/bin/env python3
"""Read-only, single-symbol audit of synthetic pre-cutoff daily ETF bars."""
import argparse
from datetime import date, datetime
from decimal import Decimal, localcontext
from fractions import Fraction
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import sys

CUTOFF = "2025-09-11"
MAX_BYTES = 8 << 20
NUMBER = re.compile(r"-?[0-9]{1,18}(?:\.[0-9]{1,18})?")
STAMP = re.compile(r"([0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2})(?:\.([0-9]{1,9}))?Z")
SIZES = (Fraction(5, 4), Fraction(4, 3), Fraction(3, 2),
         *map(Fraction, (2, 3, 4, 5, 6, 7, 8, 10, 12, 15, 20, 25, 30, 40, 50, 100)))
FACTORS = tuple(factor for size in SIZES for factor in (size, 1 / size))
BAND = Fraction(3, 100)
BAR_KEYS = {"timestamp", "open", "high", "low", "close", "volume"}


class Refused(ValueError):
    """Safe, fixed diagnostic only."""


def require(ok, reason="invalid_input"):
    if not ok:
        raise Refused(reason)


def local(name):
    path = Path(name)
    require(".." not in path.parts and path.name, "unsafe_path")
    if not path.is_absolute():
        require("sealed-holdout-" not in os.environ.get("PWD", "").casefold(), "unsafe_path")
        path = Path.cwd() / path
    require(path.anchor == "/" and "sealed-holdout-" not in str(path).casefold(), "unsafe_path")
    return path


def read(path):
    # Walk by descriptor so an ancestor symlink cannot redirect the read.
    flags = os.O_RDONLY | os.O_NOFOLLOW
    parent = os.open("/", flags | os.O_DIRECTORY)
    try:
        for part in path.parts[1:-1]:
            child = os.open(part, flags | os.O_DIRECTORY, dir_fd=parent)
            os.close(parent)
            parent = child
        info = os.stat(path.name, dir_fd=parent, follow_symlinks=False)
        require(stat.S_ISREG(info.st_mode) and info.st_nlink == 1 and
                0 < info.st_size <= MAX_BYTES, "unsafe_file")
        fd = os.open(path.name, flags | os.O_NONBLOCK, dir_fd=parent)
        with os.fdopen(fd, "rb") as stream:
            require(os.path.samestat(info, os.fstat(fd)), "changed_file")
            raw = stream.read(MAX_BYTES + 1)
            require(len(raw) == info.st_size and os.fstat(fd).st_ctime_ns == info.st_ctime_ns,
                    "changed_file")
            return raw
    finally:
        os.close(parent)


def unique(pairs):
    obj = dict(pairs)
    require(len(obj) == len(pairs))
    return obj


def dataset(raw, key):
    doc = json.loads(raw.decode("utf-8"), object_pairs_hook=unique)
    require(type(doc) is dict and doc.keys() == {"synthetic", "symbol", key}
            and doc["synthetic"] is True and type(doc["symbol"]) is str
            and re.fullmatch(r"[A-Z][A-Z0-9.-]{0,14}", doc["symbol"])
            and type(doc[key]) is list)
    return doc["symbol"], doc[key]


def number(text):
    require(type(text) is str and NUMBER.fullmatch(text))
    return Fraction(text)


def timestamp(row):
    require(type(row) is dict and type(row.get("timestamp")) is str)
    match = STAMP.fullmatch(row["timestamp"])
    require(match)
    require(datetime.fromisoformat(match[1]).isoformat() == match[1])
    require(match[1][:10] < CUTOFF, "cutoff")
    return match[1], (match[2] or "").ljust(9, "0")


def evidence(path, pin, symbol):
    if path is None:
        return {}
    raw = read(path)
    require(hashlib.sha256(raw).hexdigest() == pin, "action_pin_mismatch")
    name, actions = dataset(raw, "actions")
    require(name == symbol, "wrong_symbol")
    by_day = {}
    for item in actions:
        require(type(item) is dict and item.keys() == {"effective_date", "new", "old", "verified"})
        day = item["effective_date"]
        require(type(day) is str and date.fromisoformat(day).isoformat() == day)
        require(day < CUTOFF, "cutoff")
        require(day not in by_day and type(item["verified"]) is bool
                and all(type(item[k]) is int and 0 < item[k] <= 1000000 for k in ("new", "old")))
        factor = Fraction(item["new"], item["old"])
        require(factor != 1)
        by_day[day] = factor if item["verified"] else None
    return by_day


def amount(value):
    # Preserve exact non-terminating fractions (for example after a 1:3 split).
    with localcontext() as context:
        context.prec = 100
        decimal = Decimal(value.numerator) / value.denominator
        return format(decimal, "f") if decimal == value else str(value)


def discontinuity(prior, opening, jump, verified, shares):
    ratio = opening / prior
    # A candidate is a price pattern only. Never use it to change a holding.
    candidate = next((factor for factor in FACTORS if abs(ratio * factor - 1) <= BAND), None)
    if candidate is None and abs(ratio - 1) < jump:
        return None
    kind = "price_jump"
    if candidate is not None:
        kind = "split" if candidate > 1 else "reverse_split"
    result = dict(kind=kind, open_over_prior_close=str(ratio), status="unreconciled")
    if candidate is not None:
        result["candidate_new_per_old"] = str(candidate)
    if shares is not None:
        result.update(prior_value_usd=amount(shares * prior), raw_open_usd=amount(shares * opening),
                      raw_change_usd=amount(shares * (opening - prior)))
    if candidate is not None and verified == candidate:
        result.update(status="reconciled", verified_new_per_old=str(verified))
        if shares is not None:
            result.update(new_shares=amount(shares * verified),
                          reconciled_open_usd=amount(shares * verified * opening))
    return result


def audit(rows, times, actions, jump):
    findings = []
    seen = set()
    seen_days = set()
    days = [stamp[0][:10] for stamp in times]
    # One action cannot reconcile several opens on an ambiguous timeline.
    if any(a >= b for a, b in zip(days, days[1:])):
        actions = {}
    previous_close = None
    for index, (row, stamp) in enumerate(zip(rows, times, strict=True)):
        require(row.keys() == BAR_KEYS or row.keys() == BAR_KEYS | {"prior_shares"})
        opening, high, low, close, volume = (number(row[k]) for k in ("open", "high", "low", "close", "volume"))
        shares = number(row["prior_shares"]) if "prior_shares" in row else None
        require(shares is None or shares > 0)
        day = stamp[0][:10]
        at = dict(index=index, timestamp=row["timestamp"])
        if stamp in seen:
            findings.append(dict(at, kind="duplicate_timestamp"))
        elif day in seen_days:
            findings.append(dict(at, kind="duplicate_session"))
        if index and stamp < times[index - 1]:
            findings.append(dict(at, kind="unsorted_timestamp"))
        seen.add(stamp)
        seen_days.add(day)
        if min(opening, high, low, close) <= 0:
            findings.append(dict(at, kind="nonpositive_ohlc"))
        if high < max(opening, close):
            findings.append(dict(at, kind="invalid_high"))
        if low > min(opening, close):
            findings.append(dict(at, kind="invalid_low"))
        if volume <= 0:
            findings.append(dict(at, kind="zero_volume" if volume == 0 else "negative_volume"))
        if previous_close is not None and previous_close > 0 and opening > 0:
            gap = discontinuity(previous_close, opening, jump, actions.get(day), shares)
            if gap:
                findings.append(dict(at, **gap))
        previous_close = close
    return findings


def run(args):
    path = local(args.bars)
    require((args.actions is None) == (args.actions_sha256 is None), "action_pin_required")
    action_path = local(args.actions) if args.actions is not None else None
    jump = number(args.jump)
    require(jump > 0)
    symbol, rows = dataset(read(path), "bars")
    require(rows)
    # Refuse the entire input before comparing any prices or emitting findings.
    times = [timestamp(row) for row in rows]
    actions = evidence(action_path, args.actions_sha256, symbol)
    findings = audit(rows, times, actions, jump)
    status = "defects" if findings else "clean"
    if any(item.get("status") == "unreconciled" for item in findings):
        status = "unreconciled"
    return dict(symbol=symbol, bars=len(rows), jump=str(jump), status=status, findings=findings)


def main():
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("bars")
    parser.add_argument("--jump", default="0.20", help="absolute fractional gap threshold")
    parser.add_argument("--actions", help="synthetic action evidence JSON")
    parser.add_argument("--actions-sha256", help="independently supplied SHA-256 of the exact evidence bytes")
    args = parser.parse_args()
    try:
        report = run(args)
        code = int(bool(report["findings"]))
    except (OSError, ValueError, RecursionError) as exc:
        reason = str(exc) if isinstance(exc, Refused) else "invalid_input"
        report = dict(status="refused", reason=reason)
        code = 2
    report.update(synthetic=True, tier3_locked=True, cutoff_exclusive=CUTOFF + "T00:00:00Z")
    print(json.dumps(report, sort_keys=True, separators=(",", ":")))
    return code


if __name__ == "__main__":
    sys.exit(main())
