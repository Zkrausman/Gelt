"""Batch 26. No discovery or historical results. Optional pinned projection dry run."""
import argparse
from fractions import Fraction as F
from pathlib import Path
import sys

from research.campaigns.batch21_vintage_macro_signals import gross_bps
from research.datalake import crypto_volume_projection as volume
from research.factory.ledger import encode

DAY, require = volume.DAY, volume.require
WINDOW = 28
CAP, FLOOR = 225, 150
TARGET_BP = 150
FEES = (40, 50)
RULES = ("cmf28", "unweighted", "price_only")


def scores(rows, t):
    """Exactly [t-29, t-2] inclusive. Zero ranges still supply denominator volume."""
    require(type(t) is int and t % DAY == 0 and 0 < t < volume.END, "decision date")
    require(len(rows) == WINDOW, "missing or extra bar")
    dates = range(t-(WINDOW+1)*DAY, t-DAY, DAY)
    bars = [volume.numbers(row, ts) for row, ts in zip(rows, dates, strict=True)]
    total = sum(v for _, _, _, _, v in bars)
    require(total > 0, "zero volume denominator")
    require(all(v > 0 for _, _, _, _, v in bars), "explicit zero volume")
    weighted = unweighted = F(0)
    for _, high, low, close, v in bars:
        multiplier = (2*close-high-low)/(high-low) if high != low else F(0)
        weighted += multiplier*v
        unweighted += multiplier
    return dict(cmf28=weighted/total, unweighted=unweighted/WINDOW,
                price_only=bars[-1][3]/bars[0][0]-1)


def plans(source):
    dates = volume.validate(source)
    require(len(dates) >= WINDOW+4, "need a delayed entry and a later settlement")
    panel = source["bars"]
    result = {rule: {} for rule in RULES}
    for i in range(WINDOW+1, len(dates)-1):
        ranked = {s: scores(rows[i-WINDOW-1:i-1], dates[i]) for s, rows in panel.items()}
        for rule in RULES:
            best = min(ranked, key=lambda s: (-ranked[s][rule], s))
            result[rule][i] = best if ranked[best][rule] > 0 else None
    return dates, result


def replay(panel, dates, plan, fee_bp, lag):
    """One long position or cash. No projected return is used to filter entries."""
    require(fee_bp in FEES and lag in (0, 1), "scenario")
    rate = F(fee_bp, 10000)
    cash, units, fees = F(CAP), F(0), F(0)
    held = None
    fills, trips, refused = [], [], []
    for i, ts in enumerate(dates):
        target = plan.get(i-lag) if i < len(dates)-1 else None
        if target == held:
            continue
        if held:
            price = F(panel[held][i]["o"])
            proceeds = units*price
            fees += proceeds*rate
            cash += proceeds*(1-rate)
            gross = (price/entry-1)*10000
            net = (proceeds*(1-rate)/spent-1)*10000
            require((net >= TARGET_BP) == (gross >= gross_bps(fee_bp, TARGET_BP)), "fee identity")
            trips.append((held, opened, ts, gross, net))
            held, units = None, F(0)
        if target:
            size = min(cash, F(CAP))/(1+rate)
            if size < FLOOR:
                refused.append(ts)
                continue
            held, opened, entry = target, ts, F(panel[target][i]["o"])
            units, spent = size/entry, size*(1+rate)
            cash -= spent
            fees += size*rate
            fills.append((target, ts, size))
            require(cash >= 0 and spent <= CAP and units*entry == size, "entry cash")
    require(held is None and len(fills) == len(trips), "unsettled book")
    return dict(cash=cash, fees=fees, fills=fills, trips=trips, refused=refused)


def hurdles():
    result = []
    for fee in FEES:
        gross = gross_bps(fee, TARGET_BP)
        result.append(dict(multiplier=2, side_bp=fee, net_target_bp=TARGET_BP,
                           gross_bp=str(gross), minimum_whole_gross_bp=-(-gross//1)))
    return result


def readiness():
    return dict(**volume.POLICY, batch=26, candidate="crypto_cmf28",
                readiness="AWAITING_VOLUME_PROJECTION", scope="Train+Val",
                cutoff_exclusive_utc="2025-09-11T00:00:00Z", holdout_accessed=False,
                owner_btc_floor="0.000207247", sleeve_usd=CAP, floor_usd=FLOOR,
                window_days=WINDOW, last_bar="t-2", lag_days=[0, 1], controls=list(RULES[1:]),
                volume_source="venue_native", volume_unit="base_asset",
                venues=["coinbase", "alpaca"], hurdles=hurdles(),
                inputs_loaded=False, historical_results=None)


def inspect_projection(path, pin):
    """Exercise accounting on supplied bytes. No approved native source pins exist yet."""
    source = volume.load(path, pin)
    dates, schedule = plans(source)
    cases = []
    for rule in RULES:
        for lag in (0, 1):
            for fee in FEES:
                run = replay(source["bars"], dates, schedule[rule], fee, lag)
                cases.append(dict(rule=rule, lag_days=lag, side_bp=fee,
                                  completed=len(run["trips"]), refused=len(run["refused"])))
    report = readiness()
    report.update(inputs_loaded=True, dry_run=dict(evidence="SUPPLIED_UNVERIFIED",
                  manifest_sha256=pin, venue=source["venue"], days=len(dates), cases=cases))
    return report


def main():
    sys.addaudithook(volume.offline)
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--projection", type=Path)
    parser.add_argument("--manifest-sha256")
    args = parser.parse_args()
    try:
        require((args.projection is None) == (args.manifest_sha256 is None), "incomplete pin")
        report = readiness() if args.projection is None else inspect_projection(
            args.projection, args.manifest_sha256)
    except volume.ERRORS:
        sys.exit("NOT_SCORED: invalid or incomplete volume projection")
    sys.stdout.buffer.write(encode(report))


if __name__ == "__main__":
    main()
