"""Batch 3 offline daily campaign. No provider, compiler or broker calls."""
import argparse
import csv
from datetime import datetime, timedelta
from decimal import localcontext
from fractions import Fraction as F
import io
import json
import math
import os
from pathlib import Path
import re
import statistics
import sys

from research.datalake import lake

# The existing intake oracle uses sibling imports and benchmark519 changes
# decimal precision on import. Keep those setup effects local.
HERE = Path(__file__).resolve().parent
with localcontext():
    original = sys.path[:]
    try:
        sys.path.insert(0, str(HERE.parent / "intake"))
        import v4_math
        import v4_gate
    finally:
        sys.path[:] = original

FREEZE = "77ce8931cfbe803756950f862abba898d36b718d"
PIN = "cab650f5caf27d0924918a31f258fdcd4899d1c66c430df5a7b52fa90f21d885"
raw = (HERE / "batch3_preregistration.json").read_bytes()
if lake.digest(raw) != PIN:
    raise ValueError("changed registration")
PLAN = json.loads(raw)
COINS = PLAN["symbols"]
COSTS = PLAN["slippage_bps"]
TRIALS = {f"{s}:{name}": (s, name) for s in COINS for name in PLAN["signals"]}
N = PLAN["N_trials"]
if len(TRIALS) != N or tuple(COINS) != lake.SYMBOLS:
    raise ValueError("changed trial matrix")
DAY = timedelta(days=1)
BAD = (ValueError, TypeError, KeyError, IndexError, OSError, ArithmeticError, AttributeError)


def history(root, pin, now):
    """Require external manifest pin before reading any observations."""
    coverage = {s: dict(status="MISSING") for s in COINS}
    try:
        entries = lake.catalog(root)
        if not isinstance(entries, dict):
            raise ValueError
        actual = None
        if entries:
            provider = lake.provenance(entries)
            payload = json.loads((root/"manifest.json").read_bytes())["manifest"]
            if (type(payload["schema_version"]) is not int or payload["schema_version"] != 1
                    or lake.encode(payload["series"]) != lake.encode(entries)):
                raise ValueError
            actual = lake.digest(lake.encode(payload))
    except BAD:
        return {s: dict(status="BAD_CATALOG") for s in COINS}, {}, None
    panel = {}
    for s in COINS:
        key = s + ":1Day"
        if key not in entries:
            continue
        record = coverage[s]
        if actual != pin or not pin:
            record.update(status="UNPINNED")
            continue
        entry = entries[key]
        try:
            if (entry["symbol"] != s or entry["timeframe"] != "1Day"
                    or (entry["source"], entry["feed"]) != provider
                    or not re.fullmatch("[0-9a-f]{64}", entry["sha256"])):
                raise ValueError
            start, end, fetched = (lake.parse(entry[k]) for k in ("start", "end", "fetched_at"))
            if (type(entry["count"]) is not int or entry["count"] < 1
                    or any(lake.stamp(d) != entry[k] for d, k in
                           ((start, "start"), (end, "end"), (fetched, "fetched_at")))
                    or start >= end or end > min(now, fetched) or fetched > now
                    or any(lake.boundary(d, DAY) != d for d in (start, end))):
                raise ValueError
            rows = lake.read(root, entry)
            if (not rows or len(rows) != entry["count"] or rows[0]["t"] != entry["minimum"]
                    or rows[-1]["t"] != entry["maximum"] or any(
                        set(r) != set("tohlcv") or lake.stamp(lake.parse(r["t"])) != r["t"]
                        for r in rows)):
                raise ValueError
            audit = lake.inspect(rows, "1Day", start, end, min(fetched, now))
            record.update(audit, count=len(rows), first=rows[0]["t"], last=rows[-1]["t"],
                          sha256=entry["sha256"])
            if audit["status"] == "PASS":
                if end != lake.boundary(fetched, DAY):
                    record.update(status="STALE")
                else:
                    panel[s] = rows
        except BAD:
            record.update(status="INVALID")
    return coverage, panel, actual


def overlap(panel):
    entries = {s: dict(timeframe="1Day", start=rows[0]["t"],
                       end=lake.stamp(lake.parse(rows[-1]["t"])+DAY)) for s, rows in panel.items()}
    split = lake.split(entries)
    start, end = split["train"][0], split["untouched_holdout"][1]
    dates = [r["t"] for r in panel[COINS[0]] if start <= r["t"] < end]
    a, b = 3*len(dates)//5, 4*len(dates)//5
    if min(b-a, len(dates)-b) < 160 or a < 254:
        raise ValueError("insufficient overlap")
    aligned = {}
    for s in COINS:
        rows = [r for r in panel[s] if start <= r["t"] < end]
        if [r["t"] for r in rows] != dates:
            raise ValueError("unaligned")
        aligned[s] = rows
    return aligned, split, dates, a, b


def dated_rates(raw, dates):
    reader = csv.DictReader(io.StringIO(raw.decode()), strict=True)
    if reader.fieldnames != ["date", "yield"]:
        raise ValueError("expected date,yield")
    rates = {}
    for row in reader:
        if None in row or not re.fullmatch(r"-?[0-9]+(?:[.][0-9]+)?", row["yield"] or ""):
            raise ValueError("invalid dated rate row")
        day = datetime.strptime(row["date"], "%Y-%m-%d").date()
        rate = F(row["yield"])/365
        if day in rates or rate <= -1 or day.isoformat() != row["date"]:
            raise ValueError("invalid dated yield")
        rates[day] = rate
    return [rates[lake.parse(t).date()-DAY] for t in dates]


def rv_scale(bars, day):
    window = bars[day-22:day-1]
    rv = statistics.stdev(float(y["Close"]/x["Close"]-1)
                          for x, y in zip(window, window[1:])) * math.sqrt(365)
    return F(str(min(1., .4/rv))) if rv else F(0)


def targets(bars, start, name, bp):
    signals = [dict(kind=k, n=n, m=m) for k, n, m in PLAN["signals"][name]]
    packet = dict(signals=signals, stop_bp=3500 if name == "rsi14_stop35" else 0)
    for day, (weight, _, stop) in enumerate(v4_math.oracle(packet, bars, start, bp, ()), start):
        if name == "blend8_rv20":
            weight *= rv_scale(bars, day)
        yield weight, stop


def account(rows, steps, bp, rates, capital=10000):
    cash = previous = F(capital)
    units = F(0)
    slip = F(bp, 10000)
    trades = 0
    returns = []
    for i, (bar, (weight, stop), rate) in enumerate(zip(rows, steps, rates, strict=True)):
        cash, units, turn = v4_math.b.trade(cash, units, bar["Open"], weight, slip)
        trades += int(turn > 0)
        if bool(weight) != bool(units):
            raise ValueError("unfilled transition")
        if not units:
            cash *= 1+rate
        if stop or i == len(rows)-1:
            cash, units, sale = v4_math.b.trade(cash, units, stop or bar["Close"], F(0), slip)
            trades += int(sale > 0)
            if units:
                raise ValueError("unfilled liquidation")
        equity = cash + units*bar["Close"]
        returns.append(float(equity/previous-1))
        previous = equity
    return returns, trades


def static(a, b, weight):
    x, y, previous = 1-weight, weight, 1.
    for ra, rb in zip(a, b, strict=True):
        x *= 1+ra
        y *= 1+rb
        yield (x+y)/previous-1
        previous = x+y


def replay(panel, start, end, rates, control=False):
    paths, ab = {}, []
    for s in COINS:
        bars = [{field: F(str(row[field[0].lower()])) for field in ("Open", "High", "Low", "Close")}
                for row in panel[s][:end]]
        for name in PLAN["signals"]:
            key = f"{s}:{name}"
            paths[key] = {}
            steps = list(targets(bars, start, name, 5))
            for bp in COSTS:
                if bp != 5 and name == "rsi14_stop35":
                    steps = list(targets(bars, start, name, bp))
                paths[key][bp] = account(bars[start:], steps, bp, rates)
                if control and bp == 5 and (s, name) in ((COINS[0], "sma20_100"), (COINS[1], "brk150")):
                    ab.append(account(bars[start:], steps, bp, rates, 5000)[0])
    return paths, list(static(*ab, .5)) if control else None


def net(values):
    return math.prod(1+r for r in values)-1


def validation(panel, start, end, rates):
    paths, _ = replay(panel, start, end, rates)
    nets = {k: {str(bp): net(x) for bp, (x, _) in costs.items()} for k, costs in paths.items()}
    result = {}
    for key, (symbol, name) in TRIALS.items():
        evidence = {}
        for bp in COSTS:
            rs = paths[key][bp][0]
            peers = sum(nets[f"{s}:{name}"][str(bp)] > 0 for s in COINS if s != symbol)
            blocks = sum(net(rs[i*len(rs)//5:(i+1)*len(rs)//5]) > 0 for i in range(5))
            evidence[str(bp)] = dict(peer_wins=peers, block_wins=blocks, net=nets[key][str(bp)])
        minimum = min(min(x["peer_wins"], x["block_wins"]) for x in evidence.values())
        label = ("FRAGILE_SPIKE" if minimum <= 1 else "ROBUST_PLATEAU"
                 if minimum >= 4 and min(nets[key].values()) > 0 else "MIXED")
        result[key] = dict(robustness=label, selected=label == "ROBUST_PLATEAU", validation=evidence)
    return result


def risk(rs):
    wealth = peak = 1.
    dd = 0.
    for r in rs:
        wealth *= 1+r
        peak = max(peak, wealth)
        dd = max(dd, 1-wealth/peak)
    sr = v4_gate.sharpe(rs)
    return dict(sharpe=None if sr is None else sr*math.sqrt(365), max_dd=dd, net=wealth-1)


def qualifies(row):
    return (row["selected"] and min(row["net_by_bp"].values()) > 0 and row["trades"] >= 15
            and row["dsr"] is not None and row["dsr"] >= .95
            and row["bonferroni_p"] is not None and row["bonferroni_p"] <= .05
            and row["corr_ab"] is not None and abs(row["corr_ab"]) < .5
            and row["delta_sharpe"] is not None and row["delta_sharpe"] > 0
            and row["delta_dd"] <= 0)


def evaluate(panel, a, b, rates):
    pre = validation(panel, a, b, rates[:b-a])
    paths, ab = replay(panel, b, len(panel[COINS[0]]), rates[b-a:], control=True)
    series = {k: paths[k][5][0] for k in TRIALS}
    hurdle = v4_gate.hurdle([v4_gate.sharpe(rs) for rs in series.values()], len(ab))
    series["AB"] = ab
    base = risk(ab)
    matrix = {}
    for k, r in series.items():
        matrix[k] = {j: statistics.correlation(r, x) if min(r) != max(r) and min(x) != max(x)
                     else None for j, x in series.items()}
    rows = []
    for k, (symbol, name) in TRIALS.items():
        rs, trades = paths[k][5]
        dsr, p = v4_gate.inference(rs, hurdle, N)
        mix = risk(list(static(ab, rs, .1)))
        delta = None if None in (mix["sharpe"], base["sharpe"]) else mix["sharpe"]-base["sharpe"]
        row = dict(trial=k, symbol=symbol, rule=name, **pre[k], holdout=risk(rs),
                   net_by_bp={str(bp): net(x) for bp, (x, _) in paths[k].items()},
                   trades=trades, dsr=dsr, bonferroni_p=p, corr_ab=matrix[k]["AB"],
                   delta_sharpe=delta, delta_dd=mix["max_dd"]-base["max_dd"])
        row["status"] = "QUALIFIED" if qualifies(row) else "REJECTED"
        rows.append(row)
    return dict(rows=rows, correlation=matrix, ab=base, daily_sharpe_hurdle=hurdle)


def unscored(reason, coverage, manifest):
    rows = [dict(trial=k, symbol=s, rule=name, status="UNSCORED", **dict.fromkeys(
        ("validation", "robustness", "selected", "holdout", "trades", "net_by_bp",
         "dsr", "bonferroni_p", "corr_ab", "delta_sharpe", "delta_dd")))
            for k, (s, name) in TRIALS.items()]
    return dict(schema="gelt.batch3.cross_asset.v1", freeze_commit=FREEZE, protocol_sha256=PIN,
                N_trials=N, coverage=coverage, manifest_sha256=manifest, rates_sha256=None,
                status="UNSCORED", reason=reason, split=None, rows=rows, correlation=None,
                ab=None, daily_sharpe_hurdle=None, go_allowlist_expansion_request=[])


def campaign(root, pin, confirmed, rates_file=None, rates_pin=None):
    coverage, panel, manifest = history(root, pin, datetime.now(lake.UTC))
    report = unscored("MISSING_OR_UNVERIFIED_HISTORY", coverage, manifest)
    if len(panel) != len(COINS):
        return report
    if not confirmed:
        report["reason"] = "UNCONFIRMED_HOLDOUT"
        return report
    try:
        aligned, split, dates, a, b = overlap(panel)
    except ValueError:
        report["reason"] = "INSUFFICIENT_COMMON_HISTORY"
        return report
    report["split"] = split
    rates = [F(0)] * (len(dates)-a)
    if rates_file is not None or rates_pin is not None:
        try:
            raw = rates_file.read_bytes()
            if lake.digest(raw) != rates_pin:
                raise ValueError
            rates = dated_rates(raw, dates[a:])
            report["rates_sha256"] = rates_pin
        except (*BAD, csv.Error):
            report["reason"] = "INVALID_OR_INCOMPLETE_RATES"
            return report
    try:
        result = evaluate(aligned, a, b, rates)
    except (ArithmeticError, ValueError):
        report["reason"] = "INCOMPLETE_REPLAY"
        return report
    report.update(result, status="SCORED", reason=None)
    report["go_allowlist_expansion_request"] = sorted({
        row["symbol"] for row in result["rows"]
        if row["status"] == "QUALIFIED" and row["symbol"] not in COINS[:2]})
    return report


def markdown(report):
    def fmt(x):
        return "—" if x is None else f"{x:.6g}" if isinstance(x, float) else str(x)

    lines = ["# Batch 3 | Six-coin v4 campaign", "",
             f"**{report['status']}** · 60 preregistered trials · "
             f"{sum(r['holdout'] is not None for r in report['rows'])} scored", "",
             f"Registration [frozen matrix](../../research/campaigns/batch3_preregistration.json) "
             f"at `{FREEZE}`. SHA-256 `{PIN}`.", "",
             "## Daily history", "", "| Coin | Coverage | Bars | First | Last |",
             "|---|---|---:|---|---|"]
    for s, c in report["coverage"].items():
        lines.append(f"| {s} | {c['status']} | {fmt(c.get('count'))} | {fmt(c.get('first'))} | {fmt(c.get('last'))} |")
    if report["reason"]:
        lines += ["", f"Reason `{report['reason']}`. No valid joint result. Missing series refer "
                  "to the supplied local lake. No provider requests, interpolation, synthetic replacement "
                  "or proxy scores. Dashes mean unavailable. No inference about strategy quality follows."]
    lines += ["", "## Registered design", "",
              "The 60 trials are ten rules per coin. The three adverse slippage tiers are mandatory "
              "sensitivities at 5/10/15 bp with 25 bp taker fees per side. The v4 oracle uses D−2 "
              "information, open execution, daily low for a triggered stop and terminal liquidation. "
              "The eight-vote blend follows the Putri and Sanjaya mapping. RV20 targets 40% annual "
              "volatility with exposure capped at one. Cash earns zero unless separately pinned prior-day "
              "annual decimal yields are supplied.", "",
              "Each daily series must end (exclusive) at the UTC midnight opening the fetch date. "
              "A verified but lagging series is STALE. Complete archived snapshots remain eligible "
              "regardless of their age at replay.", "",
              PLAN["split"], "", PLAN["selection"], "", PLAN["control"], "", PLAN["qualification"], "",
              "All returns and drawdowns are fractions. Smaller drawdown is better. Selection uses validation "
              "only. DSR and Bonferroni cover the full 60 including unselected rules. These diagnostics "
              "do not correct for earlier campaigns or serial dependence. The [JSON report](batch3-cross-asset-campaign.json) "
              "contains full precision, coverage and the 61×61 matrix when scored. A flat series has undefined correlation.",
              "", "## Full matrix", "",
              "| Trial | Validation | Selected | Net 1× | Net 2× | Net 3× | DSR | Adj p | Corr AB | Δ Sharpe | Δ DD | Status |",
              "|---|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---|"]
    for r in report["rows"]:
        nets = r["net_by_bp"] or {}
        fields = [r["trial"], r["robustness"], r["selected"], *(nets.get(str(bp)) for bp in COSTS),
                  *(r[k] for k in ("dsr", "bonferroni_p", "corr_ab", "delta_sharpe", "delta_dd", "status"))]
        lines.append("| " + " | ".join(map(fmt, fields)) + " |")
    lines += ["", "## Go Allowlist Expansion Request", "",
              ", ".join(report["go_allowlist_expansion_request"]) or "None. No eligible non-BTC/ETH result.",
              "", "## Offline use", "",
              "Run from the trusted checkout root with a fresh output directory. Use "
              "`python3 -m research.campaigns.batch3_cross_asset --lake DIR --manifest-sha256 HEX "
              "--confirm-untouched --out-dir OUT` only for a separately verified historical snapshot. "
              "The manifest pin covers the canonical lake payload. Optional `--rates CSV --rates-sha256 HEX` "
              "pins exact CSV bytes. The caller must establish origin and prior holdout isolation. Checksums "
              "cannot establish either. Preserve the reservation and reports. A fresh directory cannot prevent "
              "a deliberate rerun elsewhere. No Go allowlist edits, live activation or trading authority.", ""]
    return "\n".join(lines)


def main(argv=None):
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--lake", type=Path, default=Path(os.getenv("GELT_DATA_DIR", ".gelt/lake")))
    cli.add_argument("--manifest-sha256")
    cli.add_argument("--confirm-untouched", action="store_true")
    cli.add_argument("--rates", type=Path)
    cli.add_argument("--rates-sha256")
    cli.add_argument("--out-dir", type=Path, default=Path("docs/research"))
    args = cli.parse_args(argv)
    root = args.out_dir
    output = root / "batch3-cross-asset-campaign.json"
    doc = output.with_suffix(".md")
    candidates = root / "batch3-candidates"
    if doc.exists() or doc.is_symlink() or candidates.exists() or candidates.is_symlink():
        cli.error("prior report or candidates present")
    root.mkdir(parents=True, exist_ok=True)
    try:
        with output.open("xb") as stream:
            stream.write(lake.encode(dict(status="RESERVED", protocol_sha256=PIN)))
    except FileExistsError:
        cli.error("prior report or reservation present")
    report = campaign(args.lake, args.manifest_sha256, args.confirm_untouched,
                      args.rates, args.rates_sha256)
    lake.write(output, lake.encode(report))
    lake.write(doc, markdown(report).encode())
    for row in report["rows"]:
        if row["status"] == "QUALIFIED":
            candidate = dict(row=row, protocol_sha256=PIN, manifest_sha256=report["manifest_sha256"],
                             rates_sha256=report["rates_sha256"], split=report["split"])
            lake.write(candidates / (row["trial"].replace("/", "_").replace(":", "-")+".json"),
                       lake.encode(candidate))
    print(report["status"], report["reason"] or "COMPLETE")


if __name__ == "__main__":
    main()
