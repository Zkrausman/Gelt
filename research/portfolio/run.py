"""Screen a frozen bench packet on stdin, or replay the separate #528 protocol."""
import json
import os
import subprocess
import sys
from datetime import date
from decimal import Decimal, InvalidOperation
from fractions import Fraction as F
from itertools import combinations
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT))
from research.portfolio import orthogonal_gate
from research.stats.pbo import pbo
from research.stats.spa import spa

sys.path.insert(0, str(ROOT / "pkg/backtest/benchmark519"))
import benchmark as b

NAMES = ("A", "B", "C", "Hold", "AB", "ABC", "Vol")

# FLEET-639 factory gates against cash. These are family statistics.
PBO_LIMIT = 0.50
SPA_LIMIT = 0.05


def _family(packet, names, counts):
    """Use the complete, aligned family before any individual vetoes."""
    series = packet["candidates"]
    # The stats APIs require finite floats or ints. The orthogonality screen
    # has already checked all dates and exact Decimal returns.
    columns = [[float(row["return"]) for row in series[name]] for name in names]
    matrix = list(zip(*columns, strict=True))
    risk = pbo(matrix)
    test = spa(matrix, benchmark="cash", n_trades=counts)
    reasons = []
    if isinstance(risk, str):
        reasons.append("PBO_CSCV_" + risk)
        risk = None
    elif risk >= PBO_LIMIT:
        reasons.append("PBO_CSCV")
    if isinstance(test, str):
        reasons.append("SPA_" + test)
        probability = None
    else:
        probability = test["spa"]
        if probability > SPA_LIMIT:
            reasons.append("SPA_PVALUE")
    return risk, probability, reasons


def evaluate_bench(packet):
    """Score one frozen pre-cutoff batch, retaining every candidate."""
    if type(packet) is not dict:
        raise ValueError("expected bench object")
    request = packet.copy()
    trades = request.pop("n_trades", None)
    screen = orthogonal_gate.evaluate(request)
    names = sorted(request["candidates"])
    counts = None
    if "n_trades" in packet:
        if (type(trades) is not dict or trades.keys() != request["candidates"].keys()
                or any(type(n) is not int or n < 0 for n in trades.values())):
            raise ValueError("expected an executed trade count for each candidate")
        counts = [trades[name] for name in names]

    if not screen["candidates"]:
        risk, probability, family_reasons = None, None, [screen["disposition"]]
    elif screen["batch_width"] != len(names):
        # Never estimate family risk from a selected subset of registered trials.
        risk, probability, family_reasons = None, None, ["INCOMPLETE_FAMILY"]
    else:
        risk, probability, family_reasons = _family(request, names, counts)

    rows = {}
    for name in names:
        score = screen["candidates"].get(name)
        reasons = []
        if score is not None:
            # Use the exact comparisons, not their rounded display values.
            if not score["drawdown"]["passes"]:
                reasons.append("CRISIS_DD_CORR")
            if not score["full"]["passes"]:
                reasons.append("FULL_CORR")
            if score["dsr"] is None or score["dsr"] < orthogonal_gate.MIN_DSR:
                reasons.append("CUMULATIVE_TRIALS_DSR")
        reasons.extend(family_reasons)
        rows[name] = dict(
            crisis_dd_corr=score["drawdown"]["pearson"] if score else None,
            crisis_dd_spearman=score["drawdown"]["spearman"] if score else None,
            full_corr=score["full"] if score else None,
            drawdown_days=score["drawdown_days"] if score else None,
            cumulative_trials_dsr=score["dsr"] if score else None,
            pbo_cscv=risk, spa_pvalue=probability,
            orthogonal_verdict="REJECT" if reasons else "PASS", reject_reasons=reasons)
    return dict(schema="gelt.research.portfolio.bench.v1", trials=screen["trials"],
                batch_width=screen["batch_width"], days=screen["days"],
                start=screen["start"], end=screen["end"],
                daily_dsr_hurdle=screen.get("daily_dsr_hurdle"),
                minimum_dsr=orthogonal_gate.MIN_DSR,
                dsr_assumption="Independent trials and observations, dispersion estimated "
                               "from submitted Sharpes with a sampling-error floor.",
                family=dict(candidates=names, spa_benchmark="cash", n_trades=trades,
                            pbo_exclusive_max=PBO_LIMIT, spa_inclusive_max=SPA_LIMIT),
                candidates=rows)


def bench_cli():
    try:
        packet = json.loads(sys.stdin.buffer.read().decode("utf-8"),
                            object_pairs_hook=orthogonal_gate._unique, parse_float=Decimal)
        result = json.dumps(evaluate_bench(packet), allow_nan=False,
                            sort_keys=True, separators=(",", ":"))
    except (ValueError, InvalidOperation, OverflowError, RecursionError):
        print("invalid bench input", file=sys.stderr)
        return 2
    print(result)
    return 0


def regime(tape, day):
    ratio = F(tape[day-2*b.DAY]["c"]) / F(tape[day-62*b.DAY]["c"])
    return "bull" if ratio > F(115, 100) else "bear" if ratio < F(85, 100) else "chop"


def fold(engine, tapes, year, bp):
    start, stop = date(year, 1, 1), min(date(year, 12, 31), b.LAST)
    days = [start+i*b.DAY for i in range(-152, (stop-start).days+1)]
    packet = {"Slip": bp}
    for symbol, tape in tapes.items():
        packet[symbol[:3]] = [
            dict(Symbol=symbol, Day=b.stamp(d), Open=tape[d]["o"], High=tape[d]["h"],
                 Low=tape[d]["l"], Close=tape[d]["c"]) for d in days]
    marks = json.loads(subprocess.check_output([engine], input=b.encode(packet)))
    labels = [regime(tapes["BTC/USD"], d) for d in days[152:]]
    paths = {}
    for name in NAMES:
        prior = F(10000)
        path = []
        for label, m in zip(labels, marks[name], strict=True):
            nav, cash = F(m["NAV"]), F(m["Cash"])
            if not 0 <= cash <= nav or nav <= 0:
                raise ValueError("invalid balance")
            path.append((label, nav/prior-1, F(m["Turnover"]), cash/nav))
            prior = nav
        paths[name] = path
    return paths


def corr(x, y):
    def center(values):
        mean = sum(values)/len(values)
        return [v-mean for v in values]
    a, c = center(x), center(y)
    scale = (sum(v*v for v in a)*sum(v*v for v in c)).sqrt()
    return b.display(sum(u*v for u, v in zip(a, c, strict=True))/scale) if scale else None


def panel(paths, start, bp):
    daily = {k: [b.decimal(p[1]) for p in paths[k]] for k in NAMES}
    correlations = {a+"-"+c: corr(daily[a], daily[c]) for a, c in combinations(NAMES, 2)}
    stats = {k: b.summarize([p[:3] for p in paths[k]], start) for k in NAMES}
    for k in NAMES:
        equity, row = stats[k]
        control = stats["Hold"][0]
        for point in row["curve"]:
            for field in ("equity", "drawdown"):
                point[field] = b.display(F(point[field]))
        yield dict(strategy_id=k, symbol={"A": "BTC/USD", "B": "ETH/USD", "C": "BTC/USD"}.get(k, "BTC/USD + ETH/USD"),
                   dataset_sha256=b.PIN, fee_tier=f"taker25-slip{bp}", status="SCORED",
                   oos_start=b.stamp(start), oos_end=b.stamp(start+len(paths[k])*b.DAY),
                   evidence_note="Offline annual resets, modeled fills vs equal hold",
                   outcome="beat" if equity > control else "lose" if equity < control else "tie",
                   mean_cash_weight=b.display(sum(b.decimal(p[3]) for p in paths[k])/len(paths[k])),
                   correlations=correlations, **row)


def score(engine, tapes):
    for bp in (5, 10):
        combined = {k: [] for k in NAMES}
        for year in range(2022, 2027):
            paths = fold(engine, tapes, year, bp)
            for k in NAMES:
                combined[k].extend(paths[k])
            yield from panel(paths, date(year, 1, 1), bp)
        yield from panel(combined, date(2022, 1, 1), bp)


def main(cache, out):
    gaps = []
    tapes = b.load(cache, gaps)
    if gaps:
        raise ValueError(gaps[0])
    out.mkdir(mode=0o700)
    engine = out.resolve() / "engine"
    subprocess.run(["go", "build", "-o", engine, "./research/portfolio"], check=True,
                   env=dict(os.environ, GOPROXY="off", GOTELEMETRY="off"))
    try:
        rows = list(score(engine, tapes))
    finally:
        engine.unlink()
    payload = b.encode(dict(schema_version="gelt-benchmark-leaderboard/v1", data_gaps=[], rows=rows))
    if len(payload) > 16 << 20:
        raise ValueError("viewer size limit")
    (out/"leaderboard.json").write_bytes(payload)
    (out/"multi-strategy-portfolio-report.md").write_text(report(rows), encoding="utf-8")


def fmt(value, factor=1):
    return "—" if value is None else f"{Decimal(value)*factor:.2f}"


def report(rows):
    lines = ["""# BTC and ETH portfolio replay

**No blend preserved BTC SMA's net return while cutting its drawdown at both costs.**
All three reduced its drawdown. All three had larger drawdowns than ETH BRK150.
The fixed and volatility-sized thirds both improved on BTC BRK150 in return
and drawdown at both costs. The extra protection from volatility sizing
versus fixed thirds cost substantial return.

A is BTC SMA 20/100 and B is ETH BRK150, both ROBUST_PLATEAU in #341.
C is BTC BRK150, rated MIXED. Hold splits BTC and ETH equally. AB starts
50/50 and ABC starts in thirds. Vol uses the same thirds with #342's
20-return, 40% annual volatility target per sleeve, capped at 100% and
zero at zero volatility. It does not target portfolio volatility.

Each year starts with $10,000 split among isolated books. Weights drift.
Cash stays in its book. No cross-book netting or fitting. The 2,180 Alpaca
daily bars per asset include 2021 warmup and 1,815 scored days through
December 20, 2026. Decisions use closes through D−2 at open D. Final close
sales include costs and any dust remains marked. Each fill incurs 25 bp
taker plus adverse slippage. The $10 minimum and receipt floors apply
independently. Combined returns compound across resets with a continuous peak.

Volatility and zero-rate Sharpe use daily returns and 365 days. DD is peak
drawdown magnitude, turnover is cumulative gross traded / pretrade NAV,
cash is mean closing cash share. Bull, bear and chop compound only days
in each BTC regime (60-day change through D−2 above +15%, below −15%,
or otherwise). A dash means unavailable. Correlations use daily net returns.

The strategies were positively correlated. Both breakouts spent most of
the period in cash. All blends gained most in bull conditions and lost
in chop. Flat breakout bear returns offer little evidence of downside
protection while invested. These are retrospective comparisons on reused
history and confer no Paper qualification."""]
    for tier in ("taker25-slip5", "taker25-slip10"):
        group = [r for r in rows if r["fee_tier"] == tier]
        lines.extend(["", "## " + tier, ""])
        for r in group[-7:] + group[:-7]:
            if r["strategy_id"] == "A":
                period = "Combined" if len(r["curve"]) > 367 else r["oos_start"][:4]
                counts = "/".join(str(g["sample_count"]) for g in r["regimes"])
                rho = r["correlations"]
                lines.extend([f"### {period}", "",
                              f"Bull/bear/chop days {counts}. Pearson A–B {fmt(rho['A-B'])}, "
                              f"A–C {fmt(rho['A-C'])}, B–C {fmt(rho['B-C'])}.", "",
                              "|Book|Net %|Vol %|Sharpe|DD %|Turnover ×|Cash %|Bull %|Bear %|Chop %|",
                              "|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|"])
            fields = [fmt(r[key], scale) for key, scale in (
                ("net_return", 100), ("annualized_vol", 100), ("sharpe", 1),
                ("max_drawdown", 100), ("turnover", 1), ("mean_cash_weight", 100))]
            fields.extend(fmt(g["net_return"], 100) for g in r["regimes"])
            lines.append("|" + "|".join([r["strategy_id"], *fields]) + "|")
            if r["strategy_id"] == "Vol":
                lines.append("")
    lines.append(f"Source page SHA-256 `{b.PIN}`. See [protocol](../specs/FLEET-528.md).")
    return "\n".join(lines)+"\n"


if __name__ == "__main__":
    if sys.argv[1:] == ["--bench"]:
        sys.exit(bench_cli())
    if len(sys.argv) != 3 or sys.argv[1].startswith("-"):
        sys.exit("usage: run.py --bench | CACHE OUT")
    main(*map(Path, sys.argv[1:]))
