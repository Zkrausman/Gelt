#!/usr/bin/env python3
"""Read local synthetic fill and quote JSONL. Positive basis points denote cost."""
import argparse
from datetime import datetime
from decimal import Context, Decimal, ROUND_HALF_EVEN, localcontext
import json
import os
from pathlib import Path
import re
import stat
import sys


LOCKS = dict(paper_queue_fill_proven=False, tier3_locked=True, activation=False,
             route="ROUTE_SHADOW_ONLY", status="NOT_QUALIFIED")
KEY = ("venue", "feed", "fill_id")
FILL = {*KEY, "side", "price", "notional_usd", "fill_utc"}
QUOTE = {*KEY, "horizon_s", "quote_utc", "bid", "ask"}
LIMIT = 8 << 20
NS = 10**9
CUTOFF = datetime(2025, 9, 11).toordinal() * 86400 * NS


def require(condition):
    if not condition:
        raise ValueError("invalid fixture")


def unique(pairs):
    result = dict(pairs)
    require(len(result) == len(pairs))
    return result


def reject(_):
    raise ValueError("decimal strings required")


def check_path(path):
    require(path.anchor == "/" and path.name)
    for part in path.parts:
        name = part.casefold()
        require(name not in ("..", ".git", "gelt-datalake", ".gelt-brk150-paper", ".aws", ".ssh"))
        require(all(word not in name for word in ("holdout", "sealed", ".env")))
        for y, m, d in re.findall(r"(?<![0-9])([0-9]{4})[-_]?([0-9]{2})[-_]?([0-9]{2})(?![0-9])", name):
            require(y + m + d < "20250911")


def read(path):
    # Open each component relative to the previous directory, never following links.
    path = Path(path).absolute()
    check_path(path)
    flags = os.O_RDONLY | os.O_NOFOLLOW | os.O_DIRECTORY
    fd = os.open("/", flags)
    try:
        for part in path.parts[1:-1]:
            child = os.open(part, flags, dir_fd=fd)
            os.close(fd)
            fd = child
        handle = os.open(path.name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=fd)
    finally:
        os.close(fd)
    with os.fdopen(handle, "rb") as stream:
        info = os.fstat(handle)
        require(stat.S_ISREG(info.st_mode) and info.st_nlink == 1 and info.st_size <= LIMIT)
        raw = stream.read(LIMIT + 1)
        require(len(raw) == info.st_size and info.st_ctime_ns == os.fstat(handle).st_ctime_ns)
    for line in raw.splitlines():
        yield json.loads(line.decode("utf-8"), object_pairs_hook=unique,
                         parse_float=reject, parse_constant=reject)


def stamp(text):
    match = re.fullmatch(r"([0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2})(?:[.]([0-9]{1,9}))?Z", text)
    require(match)
    at = datetime.fromisoformat(match[1])
    seconds = at.toordinal() * 86400 + at.hour * 3600 + at.minute * 60 + at.second
    instant = seconds * NS + int((match[2] or "").ljust(9, "0"))
    require(instant < CUTOFF)
    return instant


def amount(text):
    require(type(text) is str and re.fullmatch(r"(?:0|[1-9][0-9]{0,15})(?:[.][0-9]{1,16})?", text))
    return Decimal(text)


def key(row, fields):
    require(type(row) is dict and row.keys() == fields)
    values = tuple(row[k] for k in KEY)
    require(all(type(v) is str and re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}", v) for v in values))
    return values


def quote_index(rows):
    quotes = {}
    for row in rows:
        identity = key(row, QUOTE)
        horizon = row["horizon_s"]
        require(type(horizon) is int and horizon in (0, 15, 60))
        slot = identity, horizon
        sample = stamp(row["quote_utc"]), amount(row["bid"]), amount(row["ask"])
        # Multiple observations for a slot are ambiguous, regardless of input order.
        quotes[slot] = None if slot in quotes else sample
    return quotes


def text(value):
    if not value:
        return "0"
    raw = format(value, "f")
    return raw.rstrip("0").rstrip(".") if "." in raw else raw


def diagnose(row, identity, quotes, age_ms, fees):
    at = stamp(row["fill_utc"])
    price = amount(row["price"])
    require(price > 0 and amount(row["notional_usd"]) > 0 and row["side"] in ("buy", "sell"))
    direction = 1 if row["side"] == "buy" else -1

    def sample(seconds):
        quote = quotes.get((identity, seconds))
        target = at + seconds * NS
        if quote is None or target >= CUTOFF:
            return None
        when, bid, ask = quote
        if 0 < bid <= ask and 0 <= target - when <= age_ms * 10**6:
            return (bid + ask) / 2, ask if direction == 1 else bid

    entry = sample(0)
    result = dict(row, fill_cost_bps=None, entry_midpoint=None,
                  entry_status="available" if entry else "unavailable", horizons={})
    if entry:
        mid, taker = entry
        result.update(entry_midpoint=text(mid), fill_cost_bps=text(direction * (price - mid) * 10000 / mid))
    for seconds in (15, 60):
        label = f"{seconds}s"
        move, net = f"adverse_move_{label}_bps", f"net_markout_{label}_bps"
        result[move] = result[net] = None
        later = sample(seconds)
        if not entry or not later:
            result["horizons"][label] = dict(status="unavailable")
            continue
        end = later[0]
        detail = dict(status="available", midpoint=text(end))
        result["horizons"][label] = detail
        result[move] = text(direction * (mid - end) * 10000 / mid)
        # Divide only after combining the exact price differences and fee terms.
        cost = direction * (price - end) * 10000
        result[net] = text(cost / mid)
        if fees is not None:
            modeled = direction * (taker - end) * 10000
            maker_fee, taker_fee = fees
            detail["modeled_taker_price"] = text(taker)
            detail["fee_sensitivity"] = {}
            for multiplier in (1, 2):
                maker_total = cost + multiplier * maker_fee * mid
                taker_total = modeled + multiplier * taker_fee * mid
                detail["fee_sensitivity"][f"{multiplier}x"] = dict(
                    maker_net_bps=text(maker_total / mid),
                    modeled_taker_net_bps=text(taker_total / mid),
                    maker_savings_bps=text((taker_total - maker_total) / mid))
    return result


def evaluate(fills, quotes, max_quote_age_ms=1000, maker_fee_bps=None, taker_fee_bps=None):
    # Keep the three windows disjoint, with both follow-up quotes strictly after the fill.
    require(type(max_quote_age_ms) is int and 0 <= max_quote_age_ms < 15000)
    require((maker_fee_bps is None) == (taker_fee_bps is None))
    result = dict(**LOCKS, schema="gelt.paper.markout.v1", max_quote_age_ms=max_quote_age_ms, fills=[])
    with localcontext(Context(prec=80, rounding=ROUND_HALF_EVEN)):
        fees = None
        if maker_fee_bps is not None:
            fees = amount(maker_fee_bps), amount(taker_fee_bps)
            require(max(fees) < 5000)
            result.update(maker_fee_bps=maker_fee_bps, taker_fee_bps=taker_fee_bps)
        index = quote_index(quotes)
        seen = set()
        for row in fills:
            identity = key(row, FILL)
            require(row["fill_id"] not in seen)
            seen.add(row["fill_id"])
            result["fills"].append(diagnose(row, identity, index, max_quote_age_ms, fees))
        require(seen)
    return result


class Once(argparse.Action):
    def __call__(self, parser, namespace, value, option_string=None):
        if getattr(namespace, self.dest) is not None:
            parser.error("duplicate flag")
        setattr(namespace, self.dest, value)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--fills", required=True, action=Once)
    parser.add_argument("--quotes", required=True, action=Once)
    parser.add_argument("--max-quote-age-ms", action=Once, help="0 to 14999, default 1000")
    parser.add_argument("--maker-fee-bps", action=Once)
    parser.add_argument("--taker-fee-bps", action=Once)
    args = parser.parse_args(argv)
    try:
        age = args.max_quote_age_ms if args.max_quote_age_ms is not None else "1000"
        require(re.fullmatch(r"0|[1-9][0-9]{0,4}", age))
        report = evaluate(read(args.fills), read(args.quotes), int(age), args.maker_fee_bps, args.taker_fee_bps)
    except (OSError, ValueError, TypeError, ArithmeticError, RecursionError):
        print("Invalid local markout fixtures or parameters", file=sys.stderr)
        return 1
    print(json.dumps(report, sort_keys=True, separators=(",", ":"), allow_nan=False))
    return 0


if __name__ == "__main__":
    sys.exit(main())
