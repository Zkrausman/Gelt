"""Offline, causal daily drift diagnostics against a frozen backtest."""
from datetime import timedelta
import math
import re
from statistics import fmean, stdev

from research import stats
from research.datalake import lake
from research.stats.bootstrap import interval, samples

WINDOW = 20
SLIP_DAYS = 5
MIN_HISTORY = 160
BOOT = dict(seed=562, n_boot=2000, mean_block_len=10)
LIMITS = dict(slow_allowance=.35, slow_watch=11, slow_decay=14,
              fast_allowance=1.5, fast_break=11, slip_relative=.75, slip_floor_bps=1)


def _series(rows, minimum):
    if not isinstance(rows, list) or len(rows) < minimum:
        raise ValueError(stats.SHORT)
    previous = None
    for row in rows:
        if not isinstance(row, dict) or row.keys() != {"bar_ts", "return", "slippage_bps"}:
            raise ValueError("invalid daily fields")
        stamp = row["bar_ts"]
        if not isinstance(stamp, str) or not re.fullmatch(r"[0-9]{4}-[0-9]{2}-[0-9]{2}T00:00:00Z", stamp):
            raise ValueError("expected UTC midnight")
        day = lake.parse(stamp)
        if previous is not None and day - previous != timedelta(days=1):
            raise ValueError("noncontiguous UTC days")
        previous = day
    returns = [r["return"] for r in rows]
    costs = [r["slippage_bps"] for r in rows]
    stats.validate(returns)
    stats.validate(costs, returns=False)
    return returns, costs


def _summary(returns, costs):
    # Compound in log space. A total loss cannot recover.
    equity = peak = 0.
    duration = longest = 0
    for r in returns:
        equity += math.log1p(r) if r > -1 else -math.inf
        peak = max(peak, equity)
        duration = duration + 1 if equity < peak else 0
        longest = max(longest, duration)
    return dict(days=len(returns), expectancy=fmean(returns),
                hit_rate=sum(r > 0 for r in returns) / len(returns),
                slippage_bps=fmean(costs), max_drawdown_days=longest)


def _bounds(values):
    reason = stats.limitation(values, MIN_HISTORY)
    if reason:
        return dict(limitation=reason, lower=None, upper=None)
    draws = [fmean(values[i] for i in indices) for indices in samples(len(values), **BOOT)]
    _, lo, hi = interval(fmean(values), draws)
    return dict(limitation=None, lower=lo, upper=hi)


def _path(returns, costs, mean, sigma, modeled):
    """One-sided loss CUSUM and faster two-sided structural CUSUM."""
    slow = down = up = 0.
    p = LIMITS
    for n, value in enumerate(returns, 1):
        z = (value - mean) / sigma
        if not math.isfinite(z):
            raise ValueError("unrepresentable residual")
        slow = max(0., slow - z - p["slow_allowance"])
        down = max(0., down - z - p["fast_allowance"])
        up = max(0., up + z - p["fast_allowance"])
        if n < SLIP_DAYS:
            continue
        realized = fmean(costs[n-SLIP_DAYS:n])
        drift = realized - modeled
        threshold = max(p["slip_floor_bps"], abs(modeled) * p["slip_relative"])
        triggers = []
        if drift >= threshold:
            triggers.append("SLIPPAGE_DRIFT")
        if slow >= p["slow_watch"]:
            triggers.append("LOSS_CUSUM")
        verdict = "WATCH" if triggers else "HEALTHY"
        if slow >= p["slow_decay"]:
            verdict = "DECAY_ALERT"
        if max(up, down) >= p["fast_break"]:
            triggers.append("FAST_UP" if up >= down else "FAST_DOWN")
            verdict = "STRUCTURAL_BREAK"
        yield dict(day=n, verdict=verdict, triggers=triggers, return_z=z,
                   slow_loss=slow, fast_up=up, fast_down=down,
                   realized_slippage_bps=realized, slippage_drift_bps=drift,
                   slippage_threshold_bps=threshold)


def evaluate(data):
    """Evaluate a single bound strategy and return its latest verdict."""
    if not isinstance(data, dict) or data.keys() != {
            "strategy_id", "mode", "rule_digest", "backtest", "forward"}:
        raise ValueError("invalid monitor fields")
    if (not isinstance(data["strategy_id"], str) or not data["strategy_id"].strip()
            # lifecycle.checkValue reserves this literal in any JSON value.
            or data["strategy_id"] == "live_allocated"
            or data["mode"] not in ("replay", "live-forward")
            or not isinstance(data["rule_digest"], str)
            or not re.fullmatch("[0-9a-f]{64}", data["rule_digest"])):
        raise ValueError("invalid lifecycle identity")
    # Go's JSON decoder would replace an unpaired surrogate, changing the ID.
    data["strategy_id"].encode("utf-8")
    back, model = _series(data["backtest"], MIN_HISTORY)
    live, costs = _series(data["forward"], SLIP_DAYS)
    if data["backtest"][-1]["bar_ts"] >= data["forward"][0]["bar_ts"]:
        raise ValueError("forward must follow backtest")
    sigma = stdev(back)
    if not sigma:
        raise ValueError(stats.FLAT)
    baseline = _summary(back, model)
    mean, modeled = baseline["expectancy"], baseline["slippage_bps"]
    first = {}
    for state in _path(live, costs, mean, sigma, modeled):
        if state["verdict"] != "HEALTHY":
            first.setdefault(state["verdict"], data["forward"][state["day"]-1]["bar_ts"])
    recent = _summary(live[-WINDOW:], costs[-WINDOW:])
    # Duration is horizon-dependent. Compare equal-length windows.
    reference = _summary(back[-recent["days"]:], model[-recent["days"]:])
    delta = {k: recent[k] - reference[k] for k in recent if k != "days"}
    bar = data["forward"][-1]["bar_ts"]
    evidence = dict(strategy_id=data["strategy_id"], mode=data["mode"],
                    rule_digest=data["rule_digest"], bar_ts=bar,
                    realized_slippage_bps=str(state["realized_slippage_bps"]),
                    modeled_slippage_bps=str(modeled))
    report = dict(schema="gelt.monitor.verdict.v1", bar_ts=bar,
                  verdict=state["verdict"], first_observed=first, detector=state,
                  thresholds=dict(LIMITS, window_days=WINDOW, slip_days=SLIP_DAYS,
                                  min_backtest_days=MIN_HISTORY),
                  backtest=baseline, backtest_sigma=sigma, forward_days=len(live),
                  backtest_end=data["backtest"][-1]["bar_ts"],
                  forward_start=data["forward"][0]["bar_ts"],
                  rolling_reference=reference, rolling=recent, delta=delta,
                  rolling_return_z=(recent["expectancy"] - mean) / sigma,
                  confidence=dict(metric="daily_expectancy", level=.95,
                                  method="stationary_bootstrap_percentile",
                                  backtest=_bounds(back), forward=_bounds(live),
                                  min_days=MIN_HISTORY, **BOOT),
                  lifecycle_evidence=[evidence])
    lake.encode(report)  # Reject non-finite derived values for API callers too.
    return report
