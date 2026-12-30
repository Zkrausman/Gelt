#!/usr/bin/env python3
"""Measure 60-second parent shortfall from synthetic local JSONL fixtures."""
import argparse
from decimal import Context, Decimal, ROUND_HALF_EVEN, localcontext
import json
from pathlib import Path
import re
import sys

if __package__:
    from . import markout_diagnostic as fixture
else:
    # Isolated script mode (-I) omits the script directory.
    sys.path.insert(0, str(Path(__file__).resolve().parent))
    import markout_diagnostic as fixture


IDENTITY = ("venue", "feed", "symbol", "parent_id")
INTENT = {*IDENTITY, "side", "intent_utc", "quantity", "fills"}
FILL = {"fill_id", "fill_utc", "quantity", "price", "fee_usd"}
QUOTE = {*IDENTITY, "horizon_s", "quote_utc", "bid", "ask"}
WINDOW = 60
BPS = Decimal(10000)
INVALID = (OSError, ValueError, TypeError, ArithmeticError, RecursionError)
require = fixture.require
text = fixture.text


def identifier(value):
    require(type(value) is str and re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_.:/-]{0,127}", value))
    return value


def key(row):
    require(type(row) is dict and row.keys() >= set(IDENTITY))
    return tuple(identifier(row[field]) for field in IDENTITY)


def quote_index(rows):
    slots = {}
    for row in rows:
        identity = key(row)
        horizon = row.get("horizon_s")
        require(type(horizon) is int and horizon in (0, WINDOW))
        # Enforce the fixture cutoff even for unmatched or duplicate quotes.
        require("quote_utc" in row)
        when = fixture.stamp(row["quote_utc"])
        slot = identity, horizon
        # Never pick a winner among competing observations for the same slot.
        slots[slot] = None if slot in slots else (row, when)
    return slots


def sample(slots, identity, horizon, target, max_age_ns):
    slot = identity, horizon
    if slot not in slots:
        return dict(status="UNAVAILABLE", reason="missing")
    if slots[slot] is None:
        return dict(status="UNAVAILABLE", reason="ambiguous")
    row, when = slots[slot]
    try:
        require(row.keys() == QUOTE)
        bid, ask = fixture.amount(row["bid"]), fixture.amount(row["ask"])
        require(bid > 0 and ask > 0)
    except INVALID:
        return dict(status="UNAVAILABLE", reason="malformed")
    age = target - when
    if bid > ask:
        return dict(status="UNAVAILABLE", reason="crossed")
    if age < 0:
        return dict(status="UNAVAILABLE", reason="future")
    if age > max_age_ns:
        return dict(status="UNAVAILABLE", reason="stale")
    return dict(status="AVAILABLE", quote_utc=row["quote_utc"], age_ns=age,
                bid=row["bid"], ask=row["ask"], midpoint=text((bid + ask) / 2))


def summarize_fills(fills, start, end, quantity, seen):
    require(type(fills) is list)
    filled = gross = fees = Decimal(0)
    count = 0
    for fill in fills:
        require(type(fill) is dict and fill.keys() == FILL)
        fill_id = identifier(fill["fill_id"])
        require(fill_id not in seen)
        seen.add(fill_id)
        when = fixture.stamp(fill["fill_utc"])
        size = fixture.amount(fill["quantity"])
        price = fixture.amount(fill["price"])
        fee = fixture.amount(fill["fee_usd"])
        require(when >= start and size > 0 and price > 0)
        if when <= end:
            filled += size
            gross += price * size
            fees += fee
            count += 1
    require(filled <= quantity)
    return count, filled, gross, fees


def measure(parent, identity, slots, max_age_ns, seen_fills):
    require(parent.keys() == INTENT and parent["side"] in ("buy", "sell"))
    quantity = fixture.amount(parent["quantity"])
    start = fixture.stamp(parent["intent_utc"])
    end = start + WINDOW * fixture.NS
    require(quantity > 0 and end < fixture.CUTOFF)
    count, filled, gross, fees = summarize_fills(parent["fills"], start, end, quantity, seen_fills)
    row = {name: value for name, value in parent.items() if name != "fills"}
    row.update(fill_count=count, filled_quantity=text(filled), unfilled_quantity=text(quantity - filled),
               filled_notional_usd=text(gross), fees_usd=text(fees),
               status="UNAVAILABLE", parent_notional_usd=None,
               signed_execution_bps=None, opportunity_cost_unfilled_bps=None,
               fees_bps=None, total_shortfall_bps=None, exposure_completion_bps=None)
    if slots is None:
        row["reason"] = "invalid_quote_file"
        return row
    arrival = row["arrival"] = sample(slots, identity, 0, start, max_age_ns)
    mark = row["mark_60s"] = sample(slots, identity, WINDOW, end, max_age_ns)
    if arrival["status"] != "AVAILABLE" or mark["status"] != "AVAILABLE":
        return row

    mid, later = Decimal(arrival["midpoint"]), Decimal(mark["midpoint"])
    sign = 1 if parent["side"] == "buy" else -1
    denominator = quantity * mid
    execution = sign * (gross - filled * mid)
    opportunity = sign * (quantity - filled) * (later - mid)

    def bps(cost):
        return text(cost * BPS / denominator)

    # Combine exact dollar amounts before any potentially recurring division.
    row.update(status="AVAILABLE", parent_notional_usd=text(denominator),
               signed_execution_bps=bps(execution), opportunity_cost_unfilled_bps=bps(opportunity),
               fees_bps=bps(fees), total_shortfall_bps=bps(execution + opportunity + fees),
               exposure_completion_bps=text(filled * BPS / quantity))
    return row


def evaluate(intents, quotes, max_quote_age_ms=1000):
    require(type(max_quote_age_ms) is int and 0 <= max_quote_age_ms < WINDOW * 1000)
    # An unreadable row might conflict with any otherwise valid slot.
    try:
        slots = quote_index(quotes)
    except INVALID:
        slots = None
    parents = []
    seen_parents, seen_fills = set(), set()
    with localcontext(Context(prec=80, rounding=ROUND_HALF_EVEN)):
        for parent in intents:
            identity = key(parent)
            require(parent["parent_id"] not in seen_parents)
            seen_parents.add(parent["parent_id"])
            parents.append(measure(parent, identity, slots, max_quote_age_ms * 10**6, seen_fills))
    require(parents)
    return dict(**fixture.LOCKS, schema="gelt.paper.shortfall.v1", evidence="synthetic",
                horizon_s=WINDOW, max_quote_age_ms=max_quote_age_ms, parents=parents)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--intents", required=True, action=fixture.Once)
    parser.add_argument("--quotes", required=True, action=fixture.Once)
    parser.add_argument("--max-quote-age-ms", action=fixture.Once, help="0 to 59999, default 1000")
    args = parser.parse_args(argv)
    try:
        age = args.max_quote_age_ms if args.max_quote_age_ms is not None else "1000"
        require(re.fullmatch(r"0|[1-9][0-9]{0,4}", age))
        report = evaluate(fixture.read(args.intents), fixture.read(args.quotes), int(age))
    except INVALID:
        print("Invalid local intent fixtures or parameters", file=sys.stderr)
        return 1
    print(json.dumps(report, sort_keys=True, separators=(",", ":"), allow_nan=False))
    return 0


if __name__ == "__main__":
    sys.exit(main())
