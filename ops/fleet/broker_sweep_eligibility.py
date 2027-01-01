#!/usr/bin/env python3
"""Compare supplied USD sweep schedules with Batch 53 on constant cash balances."""
import argparse
from datetime import date
from decimal import Context, Decimal, localcontext
import json
import os
from pathlib import Path
import re
import stat

BALANCES = tuple(map(Decimal, ("500", "1000", "2500")))
BATCH53_APY_PCT = Decimal("4.25")  # Hypothetical effective rate from FLEET-929.
LIMIT = 1 << 20
PLAIN = re.compile(r"[0-9]{1,18}(?:\.[0-9]{1,18})?")
CADENCES = ("daily", "weekly", "monthly", "quarterly", "annually")


def require(condition):
    if not condition:
        raise ValueError("invalid sweep fixture")


def read_fixture(name):
    path = Path(name).absolute()
    require(path.anchor == "/" and path.name and ".." not in path.parts
            and "sealed-holdout-" not in str(path).casefold() and "://" not in name)
    # Pin each component before opening the next, including the final file.
    flags = os.O_RDONLY | os.O_NOFOLLOW
    parent = os.open("/", flags | os.O_DIRECTORY)
    try:
        for part in path.parts[1:-1]:
            child = os.open(part, flags | os.O_DIRECTORY, dir_fd=parent)
            os.close(parent)
            parent = child
        info = os.stat(path.name, dir_fd=parent, follow_symlinks=False)
        require(stat.S_ISREG(info.st_mode) and info.st_nlink == 1 and 0 < info.st_size <= LIMIT)
        fd = os.open(path.name, flags | os.O_NONBLOCK, dir_fd=parent)
        with os.fdopen(fd, "rb") as stream:
            require(os.path.samestat(info, os.fstat(fd)))
            raw = stream.read(LIMIT + 1)
            require(len(raw) == info.st_size and os.fstat(fd).st_ctime_ns == info.st_ctime_ns)
            return raw.decode("utf-8")
    finally:
        os.close(parent)


def unique(pairs):
    obj = dict(pairs)
    require(len(obj) == len(pairs))
    return obj


def fields(obj, *names):
    require(isinstance(obj, dict) and obj.keys() == set(names))


def number(value):
    if isinstance(value, Decimal):  # Already checked by the JSON decoder hooks.
        return value
    require(isinstance(value, str) and PLAIN.fullmatch(value))
    return Decimal(value)


def usd(value):
    amount = number(value)
    require(amount.as_tuple().exponent >= -2)
    return amount


def breakeven(tiers, annual_fee):
    """First eligible cent covering the fee within its own whole-balance tier."""
    if not annual_fee:
        return tiers[0][0]
    for i, (minimum, pct) in enumerate(tiers):
        if not pct:
            continue
        # Exact quotient and remainder avoid rounding down a sub-cent shortfall.
        cents, remainder = divmod(annual_fee * 10000, pct)
        if remainder:
            cents += 1
        candidate = max(minimum, cents / 100)
        if i + 1 == len(tiers) or candidate < tiers[i + 1][0]:
            return candidate
    return None


def compare(broker):
    fields(broker, "name", "monthly_fee_usd", "fdic_eligible", "posting_cadence", "tiers")
    require(isinstance(broker["name"], str) and broker["name"].strip()
            and type(broker["fdic_eligible"]) is bool and broker["posting_cadence"] in CADENCES
            and isinstance(broker["tiers"], list) and broker["tiers"])
    monthly = usd(broker["monthly_fee_usd"])
    annual = monthly * 12
    tiers = []
    for tier in broker["tiers"]:
        fields(tier, "min_balance_usd", "apy_pct")
        minimum = usd(tier["min_balance_usd"])
        require(not tiers or minimum > tiers[-1][0])
        tiers.append((minimum, number(tier["apy_pct"])))

    rows = []
    for balance in BALANCES:
        pct = next((rate for minimum, rate in reversed(tiers) if balance >= minimum), Decimal(0))
        gross = balance * pct / 100
        net = gross - annual
        effective = net * 100 / balance
        baseline = balance * BATCH53_APY_PCT / 100
        rows.append(dict(balance_usd=balance, eligible=balance >= tiers[0][0],
                         applied_apy_pct=pct, gross_annual_yield_usd=gross,
                         net_annual_yield_usd=net, effective_net_apy_pct=effective,
                         baseline_annual_yield_usd=baseline, delta_vs_baseline_usd=net - baseline,
                         delta_vs_baseline_pp=effective - BATCH53_APY_PCT))
    return dict(broker, monthly_fee_usd=monthly, annual_fee_usd=annual,
                tiers=[dict(min_balance_usd=m, apy_pct=p) for m, p in tiers],
                fee_breakeven_balance_usd=breakeven(tiers, annual), balances=rows)


def report(raw):
    doc = json.loads(raw, object_pairs_hook=unique, parse_int=number,
                     parse_float=number, parse_constant=number)
    fields(doc, "tier3_locked", "as_of_date", "source_note", "brokers")
    stamp = doc["as_of_date"]
    require(doc["tier3_locked"] is True and isinstance(stamp, str)
            and date.fromisoformat(stamp).isoformat() == stamp
            and isinstance(doc["source_note"], str) and doc["source_note"].strip()
            and isinstance(doc["brokers"], list) and doc["brokers"])
    # Bounded inputs fit exactly, even at the smallest positive rate.
    with localcontext(Context(prec=80)):
        brokers = [compare(b) for b in doc["brokers"]]
    require(len({b["name"] for b in brokers}) == len(brokers))
    return dict(tier3_locked=True, as_of_date=stamp, source_note=doc["source_note"],
                baseline=dict(ticket="FLEET-929", hypothetical=True, apy_pct=BATCH53_APY_PCT,
                              monthly_fee_usd=Decimal(0), posting_cadence="monthly"),
                brokers=brokers)


def decimal_text(value):
    whole, _, fraction = format(value, "f").partition(".")
    return whole + "." + fraction.rstrip("0").ljust(2, "0")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("fixture", help="local JSON schedule (see docs/specs/FLEET-948.md)")
    args = parser.parse_args()
    try:
        result = report(read_fixture(args.fixture))
    except (OSError, ValueError, RecursionError):
        parser.error("invalid or unsafe sweep fixture")
    print(json.dumps(result, sort_keys=True, default=decimal_text, separators=(",", ":")))


if __name__ == "__main__":
    main()
