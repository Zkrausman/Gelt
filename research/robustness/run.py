"""Offline FLEET-527 aggregate diagnostics. See docs/specs/FLEET-527.md."""
import json
import sys
import tempfile
from fractions import Fraction as F
from itertools import product
from pathlib import Path
from statistics import median

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "intake"))
import paper_daily as daily
from paper_daily import b

REFERENCE = "23555bed8e976d7011e2ad3238cf0cf2bfe90b885744941462abfe0da49aaacc"
SHIFTS = (0, -7, -30, -90, -180)
COSTS = (5, 10)
GRIDS = {
    "SMA20/100": ("sma", list(product((16, 20, 24), (80, 100, 120)))),
    "EMA6/95": ("arXiv:2511.00665v1", list(product((5, 6, 7), (85, 95, 105)))),
    "SMA7/21": ("arXiv:2206.00648v2", list(product((6, 7, 8), (18, 21, 24)))),
    "BRK150": ("brk150", [(n,) for n in (130, 140, 150, 160, 170)]),
}


def reproduce(cache):
    with tempfile.TemporaryDirectory() as tmp:
        out = Path(tmp) / "reference"
        daily.main(cache, out)
        raw = (out / "leaderboard.json").read_bytes()
        if b.digest(raw) != REFERENCE:
            raise ValueError("#340 leaderboard mismatch")
    return {(r["symbol"], r["strategy_id"], r["fee_tier"]):
            (r["net_return"], r["max_drawdown"]) for r in json.loads(raw)["rows"]
            if r["oos_start"] == b.stamp(daily.FOLDS[0][0])
            and r["oos_end"] == b.stamp(b.LAST + b.DAY)}


def targets(name, params, closes, days):
    if name == "hold":
        return [True] * days
    if name in ("EMA6/95", "SMA7/21"):
        packet = dict(kind=name[:3].lower(), fast=params[0], slow=params[1])
        return [s["Long"] for s in daily.signals(packet, [{"Close": c} for c in closes])]
    result = []
    for i in range(len(closes) - days, len(closes)):
        # At open i, exclude both i and i-1.
        if name == "BRK150":
            result.append(closes[i-2] > max(closes[i-2-params[0]:i-2]))
        else:
            fast, slow = params
            result.append(slow * sum(closes[i-1-fast:i-1]) >
                          fast * sum(closes[i-1-slow:i-1]))
    return result


def score(prices, name, params, shift):
    # Compound the two cost paths separately, sharing only causal decisions.
    wealth = {bp: F(1) for bp in COSTS}
    peak = wealth.copy()
    dd = dict.fromkeys(COSTS, F(0))
    prefix = max(152, params[0]+2) if name == "BRK150" else 152
    for start, end in daily.FOLDS:
        days = (end-start).days + 1
        bars = [prices[start + (shift+i)*b.DAY] for i in range(-prefix, days)]
        closes = [F(bar["c"]) for bar in bars]
        weights = targets(name, params, closes, days)
        for bp in COSTS:
            slip = F(bp, 10000)
            base = wealth[bp]
            cash, units = F(10000), F(0)
            for i, long in zip(range(prefix, len(bars)), weights, strict=True):
                cash, units, _ = b.trade(cash, units, F(bars[i]["o"]), F(long), slip)
                if i == len(bars)-1:
                    cash, units, _ = b.trade(cash, units, closes[i], F(0), slip)
                wealth[bp] = base * (cash + units*closes[i]) / 10000
                peak[bp] = max(peak[bp], wealth[bp])
                dd[bp] = max(dd[bp], 1 - wealth[bp]/peak[bp])
    return {bp: (wealth[bp]-1, dd[bp]) for bp in COSTS}


def centers(datasets, reference):
    results = {}
    for symbol, prices in datasets.items():
        for name, (source, grid) in {"hold": ("hold", [()]), **GRIDS}.items():
            scores = score(prices, name, grid[len(grid)//2], 0)
            results[symbol, name, 0] = scores
            if symbol == "ETH/USD" and source.startswith("arXiv"):
                continue
            for bp, pair in scores.items():
                key = (symbol, source, f"taker25-slip{bp}")
                if tuple(map(b.display, pair)) != reference.pop(key):
                    raise ValueError(f"center mismatch {key}")
    if reference:
        raise ValueError("unmatched reference centers")
    return results


def verdict(counts):
    if any(rate <= F(1, 4) or wins <= 1 for rate, wins, _ in counts):
        return "FRAGILE_SPIKE"
    if all(rate >= F(3, 4) and wins >= 4 and beat for rate, wins, beat in counts):
        return "ROBUST_PLATEAU"
    return "MIXED"


def pct(value):
    return format(b.decimal(value*100), ".2f")


def spread(values):
    return dict(min=pct(min(values)), median=pct(median(values)), max=pct(max(values)))


def summarize(neighbors, shifted):
    rates, costs = [], []
    for bp in COSTS:
        hold = shifted[0][1][bp][0]
        returns = [n[bp][0] for n in neighbors]
        wins = sum(r > hold for r in returns)
        rate = F(wins, len(returns))
        offsets, nets, excess = [], [], []
        for shift, (rule, control) in shifted.items():
            net, benchmark = rule[bp][0], control[bp][0]
            nets.append(net)
            excess.append(net-benchmark)
            offsets.append(dict(days=shift, net_pct=pct(net), hold_pct=pct(benchmark),
                                excess_pp=pct(net-benchmark), beat=net > benchmark))
        count = sum(x > 0 for x in excess)
        rates.append((rate, count, shifted[0][0][bp][0] > hold))
        costs.append(dict(slip_bp=bp, neighbor_wins=wins, beat_hold_pct=pct(rate),
                          neighbor_net_pct=spread(returns),
                          worst_neighbor_dd_pct=pct(max(n[bp][1] for n in neighbors)),
                          offset_wins=count, center_net_pct=spread(nets),
                          excess_pp=spread(excess), offsets=offsets))
    return dict(neighbors=len(neighbors), verdict=verdict(rates), costs=costs)


def analyze(cache):
    reference = reproduce(cache)
    gaps = []
    datasets = b.load(cache, gaps)
    if gaps:
        raise ValueError("incomplete history")
    baseline = centers(datasets, reference)
    rows = []
    for symbol, prices in datasets.items():
        holds = {s: score(prices, "hold", (), s) if s else baseline[symbol, "hold", 0]
                 for s in SHIFTS}
        for name, (_, grid) in GRIDS.items():
            center = grid[len(grid)//2]
            shifted = {s: (score(prices, name, center, s) if s else baseline[symbol, name, 0],
                           holds[s]) for s in SHIFTS}
            neighbors = [score(prices, name, p, 0) for p in grid if p != center]
            rows.append(dict(symbol=symbol, rule=name, **summarize(neighbors, shifted)))
    return dict(dataset_sha256=b.PIN, reference_sha256=REFERENCE, taker_bp=25, rows=rows)


def triple(stats):
    return " / ".join(stats[k] for k in ("min", "median", "max"))


def markdown(report):
    lines = [
        "# How stable were the daily BTC and ETH results?", "",
        "Across both costs and five start dates, the frozen tests gave these verdicts.",
        "", "|Asset|Rule|Verdict|Neighbors beating hold, 5 / 10 bp|Center wins out of 5, 5 / 10 bp|",
        "|---|---|---|---:|---:|",
    ]
    for row in report["rows"]:
        a, z = row["costs"]
        lines.append(f'|{row["symbol"]}|{row["rule"]}|{row["verdict"]}|'
                     f'{a["beat_hold_pct"]}% / {z["beat_hold_pct"]}%|'
                     f'{a["offset_wins"]} / {z["offset_wins"]}|')
    lines.extend([
        "", "The [frozen protocol](../specs/FLEET-527.md) excludes the center from each grid. "
        "ROBUST_PLATEAU requires a center win, ≥75% neighbor wins and ≥4/5 date wins at "
        "both costs. FRAGILE_SPIKE means ≤25% neighbors or ≤1/5 dates won at either cost. "
        "It can also indicate broad weakness. Other results are MIXED.",
        "", "## Neighbors on the original calendar", "",
        "Returns and peak drawdown magnitudes are percentages. Wins use exact wealth before "
        "rounding. Beating a losing hold can still mean losing money.", "",
        "|Asset|Rule|Slip bp|Center %|Hold %|Wins / neighbors|Net % min / median / max|Worst DD %|",
        "|---|---|---:|---:|---:|---:|---:|---:|",
    ])
    for row in report["rows"]:
        for c in row["costs"]:
            base = c["offsets"][0]
            lines.append(f'|{row["symbol"]}|{row["rule"]}|{c["slip_bp"]}|{base["net_pct"]}|'
                         f'{base["hold_pct"]}|{c["neighbor_wins"]} / {row["neighbors"]}|'
                         f'{triple(c["neighbor_net_pct"])}|{c["worst_neighbor_dd_pct"]}|')
    lines.extend([
        "", "## Moving the fold boundaries", "",
        "Each column gives center minus matched hold in percentage points. Shift all five "
        "folds together by the indicated days, retaining their lengths. The overlapping "
        "samples measure date sensitivity only. They provide no independent or prospective test.",
        "", "|Asset|Rule|Slip bp|Net % min / median / max|0|−7|−30|−90|−180|",
        "|---|---|---:|---:|---:|---:|---:|---:|---:|",
    ])
    for row in report["rows"]:
        for c in row["costs"]:
            deltas = "|".join(x["excess_pp"] for x in c["offsets"])
            lines.append(f'|{row["symbol"]}|{row["rule"]}|{c["slip_bp"]}|'
                         f'{triple(c["center_net_pct"])}|{deltas}|')
    lines.extend([
        "", "## Scope and reproduction", "",
        "Alpaca 2,180 UTC daily bars per asset, 2021-01-01 through 2026-12-20. "
        "Original folds start each January from 2022 through 2026 and end at year-end "
        "or the last bar. Each starts flat with $10,000 and exits at its final close. "
        "Compound across resets. Hold buys once per fold. Decisions at open D use closes "
        "through D−2. Both sides pay 25 bp taker plus 5 bp (1×) or 10 bp (2×) slippage.",
        "", "The [benchmark](real-btc-eth-benchmark.md) supplies SMA20/100 and BRK150. "
        "The [cited transfers](paper-sweep-gap-report.md) cover BTC EMA6/95 and SMA7/21 "
        "only. ETH crossovers are hypothetical. No paper replication, selection or promotion.",
        "", f'Page SHA-256 `{report["dataset_sha256"]}`.',
        "", f'Reproduced #340 leaderboard SHA-256 `{report["reference_sha256"]}`.',
        "", "[Aggregate JSON and matched holds](strategy-robustness-report.json)", "",
    ])
    return "\n".join(lines)


def main(cache, out):
    report = analyze(cache)
    out.mkdir(parents=True, exist_ok=True)
    stem = out / "strategy-robustness-report"
    stem.with_suffix(".json").write_bytes((json.dumps(report, sort_keys=True, indent=2)+"\n").encode())
    stem.with_suffix(".md").write_bytes(markdown(report).encode())


if __name__ == "__main__":
    main(*map(Path, sys.argv[1:]))
