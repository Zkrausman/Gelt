"""Offline detector exercise. Run with python3 -m research.campaigns.batch5_regime_decay."""
from pathlib import Path
import sys

from research import evals, monitor, stats, stress
from research.datalake import lake


SEED = 591
HISTORY = 160
PROTOCOL = dict(
    symbol="BTC/USD", seed=SEED, history_days=HISTORY, mode="replay",
    returns="Daily close / previous close - 1, first day from open. Cash benchmark.",
    costs="Spread in bps as slippage proxy only, not deducted from returns.",
    control="Remaining pre-event days after history.",
    fade="Same control minus 2 additional bps per forward day.",
    stress="Event days only against the preceding 160 days. Exclude recovery.",
    objective="Measure detector response to planted shifts without selecting a strategy.",
)


def daily(bars):
    """Keep gaps visible to the monitor and preserve overnight jumps."""
    rows = []
    previous = None
    for bar in bars:
        if (bar["provenance"] != stress.TAG or bar["timeframe"] != "1Day"
                or bar["symbol"] != PROTOCOL["symbol"] or bar["stale"]):
            raise ValueError("expected fresh synthetic daily bars")
        start = bar["o"] if previous is None else previous
        rows.append({"bar_ts": bar["t"], "return": bar["c"] / start - 1,
                     "slippage_bps": bar["spread_bps"]})
        previous = bar["c"]
    return rows


def fixtures():
    for scenario in ("bear", "chop", "spread"):
        bars = stress.generate(scenario, seed=SEED, symbol=PROTOCOL["symbol"])
        before = [b for b in bars if b["phase"] == "before"]
        event = [b for b in bars if b["phase"] == "event"]
        rows = daily(before + event)
        warmup = rows[:len(before)]
        if scenario == "bear":
            history, control = warmup[:HISTORY], warmup[HISTORY:]
            yield "control", history, control
            fade = [{**row, "return": row["return"] - i * 2 / 10000}
                    for i, row in enumerate(control, 1)]
            yield "fade", history, fade
        yield scenario, warmup[-HISTORY:], rows[len(before):]


def score(name, history, forward, *, real_bp=None):
    record = dict(regime=name, history_days=len(history), forward_days=len(forward),
                  input_sha256=lake.digest(lake.encode([history, forward])))
    if len(history) < monitor.MIN_HISTORY or len(forward) < monitor.SLIP_DAYS:
        return dict(record, verdict=None, limitation=stats.SHORT)
    if lake.parse(forward[0]["bar_ts"]) - lake.parse(history[-1]["bar_ts"]) != lake.STEPS["1Day"]:
        raise ValueError("noncontiguous history and forward periods")
    data = dict(strategy_id="synthetic-" + name, mode="replay", backtest=history,
                forward=forward, rule_digest=lake.digest(lake.encode([PROTOCOL, name])))
    if real_bp is not None:
        data["strategy_id"] = "retrospective-" + name
        data["rule_digest"] = lake.digest(lake.encode([WINDOW, name, real_bp, "buy-hold-exit"]))
    try:
        result = monitor.evaluate(data)
    except ValueError as error:
        if str(error) != stats.FLAT:
            raise
        return dict(record, verdict=None, limitation=stats.FLAT)
    return dict(record, verdict=result["verdict"], limitation=None,
                forward_start=result["forward_start"], first_observed=result["first_observed"],
                triggers=result["detector"]["triggers"],
                window_days=result["rolling"]["days"],
                expectancy_change_bps=round(result["delta"]["expectancy"] * 10000, 6),
                slippage_change_bps=round(result["delta"]["slippage_bps"], 6))


def scorecard():
    # Extraction conformance is an independent procedural check, not a return metric.
    directory = Path(evals.__file__).parent / "fixtures"
    traces, golden = directory / "perfect.jsonl", directory / "golden.jsonl"
    if (lake.digest(traces.read_bytes()) != "89a9895d29b803efe8a23b81deff39620c2614f7d97dbe9c77424d124acba333"
            or lake.digest(golden.read_bytes()) != "0e12b77568a2f2c6164591494af93af729a0112948d9400be3fa0193e476ae80"):
        raise ValueError("changed evaluation fixtures")
    grades = evals.grade(traces, golden)
    return dict(schema="gelt.batch5.regime-decay.v1", evidence="SYNTHETIC_ONLY",
                qualification="NOT_PROVED", protocol=PROTOCOL,
                objective_findings=evals.lint_prompts(PROTOCOL["objective"], "batch5"),
                extraction_fixture=dict(cases=grades["cases"], golden_sha256=grades["golden_sha256"],
                                        failed_sources=grades["failed_sources"],
                                        rates={key: grades[key] for key in evals.RATES}),
                regimes=[score(*case) for case in fixtures()])


WINDOW = ("2026-02-05", "2026-07-15", "2026-12-22")


def segment(bars, bp):
    previous = bars[0]["o"]
    rows = []
    for i, bar in enumerate(bars):
        gross = bar["c"]/previous
        if i == 0:
            gross *= 1-bp/10000
        if i == len(bars)-1:
            gross *= 1-bp/10000
        rows.append(dict(bar_ts=bar["t"], **{"return": gross-1}, slippage_bps=bp))
        previous = bar["c"]
    return rows


def real_decay(data):
    from research.campaigns.batch4_ensemble import COSTS, metrics
    runs = {}
    lines = ["# Batch 5 · Historical regime and decay monitor", "",
             "History covers 2026-02-05 through 2026-07-14 UTC. Forward replay covers "
             "2026-07-15 through 2026-12-21 UTC. Both segments were in the Batch 3 holdout. "
             "Each buys once at the initial open and exits at the last close. "
             "The monitor compares the last 20 days of each 160-day segment. "
             "Constant slippage inputs cannot identify spread drift. Alerts describe asset "
             "returns relative to cash and do not establish strategy alpha.", "",
             "| Stress | Asset | History net | Forward net | Δ daily mean (bp) | Last verdict |",
             "|---|---|---:|---:|---:|---|"]
    for m in (1, 2, 3):
        runs[str(m)] = {}
        for symbol in lake.SYMBOLS:
            bars = data["1Day"][symbol]
            bp = COSTS[symbol]*m
            history = segment(bars[:HISTORY], bp)
            forward = segment(bars[HISTORY:], bp)
            result = score(symbol, history, forward, real_bp=bp)
            for name, rows in (("history", history), ("forward", forward)):
                result[name] = metrics([r["return"] for r in rows])
            runs[str(m)][symbol] = result
            change = result.get("expectancy_change_bps")
            lines.append(f"| {m}× | {symbol} | {result['history']['net']:.2%} | "
                         f"{result['forward']['net']:.2%} | {change if change is not None else '—'} | "
                         f"{result['verdict'] or result['limitation']} |")
    return runs, lines


def main(argv=None):
    import argparse
    from research.campaigns import batch4_ensemble as common
    cli = argparse.ArgumentParser(description=__doc__)
    common.real_arguments(cli)
    args = cli.parse_args(argv)
    if common.real_requested(args):
        common.run_real(args, "batch5-real-regime-report", WINDOW, real_decay)
    else:
        sys.stdout.buffer.write(lake.encode(scorecard()))


if __name__ == "__main__":
    # An embedded runpy invocation inherits the host interpreter’s arguments.
    main([] if sys.argv[0] == "-c" else None)
