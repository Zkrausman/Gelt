#!/usr/bin/env python3
"""Compare synthetic USD sweep and T-Bill ETF carry from one offline JSON fixture."""
import argparse
from decimal import Context, Decimal, ROUND_HALF_EVEN, localcontext
from itertools import product
import json
import os
from pathlib import Path
import stat
import sys

if __package__:
    from . import markout_diagnostic as fixture
else:
    sys.path.insert(0, str(Path(__file__).resolve().parent))
    import markout_diagnostic as fixture


require = fixture.require
LIMIT = 64 * 1024
MAX_ROWS = 4096
LOCKS = dict(tier3_locked=True, options_live_unlock_usd="2500.00")
FIELDS = {*LOCKS, "cash_usd", "hold_days", "sweep_apy_pct", "cost_bps_per_side", "etfs"}
MODEL = ("Linear ACT/365 on fixed principal, APY prorated without compounding. "
         "ETF yields already net of expenses. Two equal switch costs, zero sweep cost.")


def read_fixture(filename):
    path = Path(filename).absolute()
    fixture.check_path(path)
    flags = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW
    directory = os.open("/", flags)
    try:
        for part in path.parts[1:-1]:
            child = os.open(part, flags, dir_fd=directory)
            os.close(directory)
            directory = child
        fd = os.open(path.name, os.O_RDONLY | os.O_NONBLOCK | os.O_NOFOLLOW, dir_fd=directory)
    finally:
        os.close(directory)
    with os.fdopen(fd, "rb") as stream:
        info = os.fstat(fd)
        require(stat.S_ISREG(info.st_mode) and info.st_nlink == 1 and info.st_size <= LIMIT)
        raw = stream.read(LIMIT + 1)
        require(len(raw) == info.st_size and os.fstat(fd).st_ctime_ns == info.st_ctime_ns)
    return json.loads(raw.decode("utf-8"), object_pairs_hook=fixture.unique,
                      parse_float=fixture.reject, parse_constant=fixture.reject)


def axis(values, parse):
    require(type(values) is list and values)
    parsed = [parse(value) for value in values]
    require(len(set(parsed)) == len(parsed))
    return sorted(parsed)


def days(value):
    require(type(value) is int and 1 <= value <= 999_999_999)
    return value


def cash(value):
    amount = fixture.amount(value)
    require(amount > 0 and amount.as_tuple().exponent >= -2)
    return amount


def compare(data):
    require(type(data) is dict and data.keys() == FIELDS)
    require(data["tier3_locked"] is True and data["options_live_unlock_usd"] == "2500.00")
    funds = data["etfs"]
    require(type(funds) is dict and funds and funds.keys() <= {"BIL", "SGOV"})
    balances = axis(data["cash_usd"], cash)
    horizons = axis(data["hold_days"], days)
    sweeps = axis(data["sweep_apy_pct"], fixture.amount)
    costs = axis(data["cost_bps_per_side"], fixture.amount)
    require(len(funds) * len(balances) * len(horizons) * len(sweeps) * len(costs) <= MAX_ROWS)

    rows = []
    # At most 16 integer + 16 fractional rate digits, 9 day digits and 16+2
    # cash digits. Keep the common denominator until the cents display.
    with localcontext(Context(prec=80, rounding=ROUND_HALF_EVEN)):
        for symbol in sorted(funds):
            fund = funds[symbol]
            require(type(fund) is dict and fund.keys() == {"net_yield_pct", "expense_ratio_pct"})
            net = fixture.amount(fund["net_yield_pct"])
            expense = fixture.amount(fund["expense_ratio_pct"])
            for sweep, side in product(sweeps, costs):
                spread_bps = (net - sweep) * 100
                hurdle = 2 * side * 365
                first = int(hurdle // spread_bps) + 1 if spread_bps > 0 else None
                for principal, horizon in product(balances, horizons):
                    edge = spread_bps * horizon - hurdle
                    scaled = principal * edge / 10000
                    display = (scaled / 365).quantize(Decimal("0.01"))
                    rows.append(dict(
                        etf=symbol, net_yield_pct=format(net, "f"), expense_ratio_pct=format(expense, "f"),
                        sweep_apy_pct=format(sweep, "f"), cost_bps_per_side=format(side, "f"),
                        cash_usd=format(principal, ".2f"), hold_days=horizon,
                        minimum_hold_days=first, net_difference_usd_x365=fixture.text(scaled),
                        net_difference_usd=format(display or Decimal(0), ".2f"),
                        preferred_vehicle="tbill_etf" if edge > 0 else "broker_usd_sweep"))
    return dict(**LOCKS, model=MODEL, rows=rows)


def markdown(report):
    lines = [
        "# Synthetic USD sweep vs T-Bill ETF", "", report["model"], "",
        "tier3_locked: true | options_live_unlock_usd: 2500.00", "",
        "Delta is ETF minus sweep, rounded to cents. Only a strictly positive unrounded "
        "delta favors the ETF. First win is in whole days.", "",
        "| ETF | Net % | Expense % | Sweep APY % | bps/side | Cash USD | Days | First win | Delta USD | Preferred |",
        "|:----|------:|----------:|------------:|---------:|---------:|-----:|----------:|----------:|:----------|",
    ]
    for row in report["rows"]:
        lines.append((
            "| {etf} | {net_yield_pct} | {expense_ratio_pct} | {sweep_apy_pct} | {cost_bps_per_side} "
            "| {cash_usd} | {hold_days} | {first} | {net_difference_usd} | {preferred_vehicle} |"
        ).format(**row, first=row["minimum_hold_days"] or "never"))
    return "\n".join(lines)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--fixture", required=True, action=fixture.Once)
    parser.add_argument("--format", choices=("json", "md"), action=fixture.Once)
    args = parser.parse_args(argv)
    try:
        report = compare(read_fixture(args.fixture))
    except (OSError, ValueError, ArithmeticError, RecursionError):
        print("Invalid local sweep fixture", file=sys.stderr)
        return 2
    print(markdown(report) if args.format == "md" else json.dumps(report, sort_keys=True))
    return 0


if __name__ == "__main__":
    sys.exit(main())
