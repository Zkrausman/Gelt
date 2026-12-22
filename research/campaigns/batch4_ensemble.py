"""Batch 4 preregistration. Synthetic diagnostics and retrospective public-lake replay."""
import argparse
from datetime import datetime, timedelta
import math
from pathlib import Path
import random
import statistics

from research import rotation, stats, stress
from research.stats.pbo import pbo
from research.stats.spa import spa
from research.datalake import lake


TRIALS = {
    "hourly": {"hourly": 1},
    "rotation": {"rotation": 1},
    "mix": {"hourly": .5, "rotation": .5},
    "overlay": {"ab": .5, "hourly": .25, "rotation": .25},
}
PROTOCOL = dict(
    schema="gelt.batch4.protocol.v1", N_trials=4, trials=TRIALS, benchmark="ab",
    hypothesis="Overlay improves annualized daily Sharpe and reduces maximum close drawdown vs AB.",
    evidence="SYNTHETIC_ONLY", historical_holdout=None,
    symbols=lake.SYMBOLS, start="2030-01-01T00:00:00Z",
    warmup_days=152, scored_days=365, warmup_seed=56601, holdout_seed=56602,
    generator="Hourly log increments: common N(0,.003) + independent N(0,.004) per coin, no drift. "
              "Start at 100, continuous opens, extrema at endpoints. Separate RNGs by partition.",
    hourly=dict(schema="crypto-rules/v5", venue="alpaca", symbol="BTC/USD", timeframe="1h",
                position="LONG", cash="zero", min_hold_hours=0, cooldown_hours=0,
                session_utc_start=0, session_utc_end=0, atr_period=0, atr_trail_mult_bps=0,
                signals=[dict(kind="donchian_channel", n=24, m=12)]),
    rotation=dict(method="raw", k=2, buffer=1, period_days=7, lookback_days=30),
    accounting="Static initial capital sleeves, no transfers, continuous units, close marks, "
               "no terminal sale. H-1 and D-1 available at open, AB uses D-2.",
    fee_bps=25, slippage_bps=[5, 10, 15],
    regime="Prior BTC 30-day return: bull >5%, bear <-5%, otherwise sideways.",
    gate="Require PBO <0.5, SPA and White RC <=0.05 vs AB for all four columns jointly, "
         "overlay-only SPA and RC <=0.05 and strictly better overlay Sharpe and smaller drawdown at EVERY cost. "
         "Undefined metrics or fewer than 15 trades in any column withhold inference. "
         "CSCV S=8, stationary bootstrap seed 552, mean block 10, 2000 draws.",
    stress=dict(scenarios=["crash", "bear", "spread", "flash", "chop", "outage", "stale"],
                seed=564, context_seed=56603,
                design="Separate BTC stress with five synthetic peer paths. Daily BTC bars "
                       "interpolated O-L-H-C over three eight-hour legs, assumed order only. "
                       "Add 22.5 bp per side across entire spread scenario for excess half-width. "
                       "Withhold outage/stale paths, no gap filling or fresh marks."),
)

PROTOCOL_SHA256 = "357eb7f44a4c3473af1ae9d7e25ad4b10b828b23f159180cc8b3c703f0e589a6"
FREEZE = "3371051deb0652e7cf6d84848587dd1509a37c26"
REPORT = Path("docs/research/batch4-ensemble-report.json")
BTC = lake.SYMBOLS[0]
PREFIX = PROTOCOL["warmup_days"]


def digest(value):
    return lake.digest(lake.encode(value))


def partition(days, seed, initial):
    rng = random.Random(seed)
    prices = initial.copy()
    paths = {s: [] for s in lake.SYMBOLS}
    for _ in range(days * 24):
        common = rng.gauss(0, .003)
        for s in paths:
            o = prices[s]
            c = o * math.exp(common + rng.gauss(0, .004))
            paths[s].append((o, max(o, c), min(o, c), c))
            prices[s] = c
    return paths


def panel(warm_seed, scored_seed, days):
    warm = partition(PREFIX, warm_seed, dict.fromkeys(lake.SYMBOLS, 100.))
    scored = partition(days, scored_seed, {s: rows[-1][3] for s, rows in warm.items()})
    return {s: warm[s] + scored[s] for s in warm}


def daily(paths, start):
    origin = lake.parse(start)
    result = {}
    for symbol, bars in paths.items():
        if len(bars) % 24:
            raise ValueError("partial day")
        result[symbol] = []
        for i in range(0, len(bars), 24):
            day = bars[i:i+24]
            result[symbol].append(dict(t=lake.stamp(origin + timedelta(hours=i)),
                                       o=day[0][0], h=max(x[1] for x in day),
                                       l=min(x[2] for x in day), c=day[-1][3]))
    return result


def hourly_book(bars, slip, fee=rotation.FEE):
    """One v5 vote. Observe prior close before each fill, carry the warmup latch."""
    vote = PROTOCOL["hourly"]["signals"][0]
    n, m = vote["n"], vote["m"]
    long = False
    cash = prior = 1.
    units = 0.
    trades = 0
    returns = []
    for i in range(n+1, len(bars)):
        close = bars[i-1][3]
        if long:
            long = close >= min(b[2] for b in bars[i-1-m:i-1])
        else:
            long = close > max(b[1] for b in bars[i-1-n:i-1])
        if i < PREFIX*24:
            continue
        o, _, _, c = bars[i]
        if long and not units:
            units, cash = cash*(1-fee)/(o*(1+slip)), 0.
            trades += 1
        elif not long and units:
            cash, units = units*o*(1-slip)*(1-fee), 0.
            trades += 1
        if i % 24 == 23:
            nav = cash + units*c
            returns.append((nav-prior)/prior)
            prior = nav
    return dict(returns=returns, trades=trades)


def blend(books, weights):
    # Unit starting NAV. Track separately compounded capital, no daily rebalancing.
    capital = list(weights.values())
    previous = 1.
    returns = []
    for row in zip(*(books[k]["returns"] for k in weights), strict=True):
        capital = [v*(1+r) for v, r in zip(capital, row)]
        nav = math.fsum(capital)
        returns.append((nav-previous)/previous)
        previous = nav
    return dict(returns=returns, trades=sum(books[k]["trades"] for k in weights))


def books_for(prices, bars, bp):
    cfg = PROTOCOL["rotation"]
    slip = bp / 10000
    books = {"hourly": hourly_book(bars, slip)}
    for name, method in (("rotation", cfg["method"]), ("ab", "ab")):
        books[name] = rotation._simulate(prices, method, cfg["k"], cfg["buffer"],
                                         cfg["period_days"], slip)
    for name in ("mix", "overlay"):
        books[name] = blend(books, TRIALS[name])
    if any(len(b["returns"]) != len(prices[0])-PREFIX for b in books.values()):
        raise ValueError("unaligned daily observations")
    return books


def metrics(values):
    if not values:
        return dict(days=0, net=None, sharpe=None, max_dd=None)
    sigma = statistics.stdev(values) if len(values) > 1 else 0.
    wealth = peak = 1.
    dd = 0.
    for r in values:
        wealth *= 1+r
        peak = max(peak, wealth)
        dd = max(dd, 1-wealth/peak)
    return dict(days=len(values), net=wealth-1, max_dd=dd,
                sharpe=statistics.fmean(values)*math.sqrt(365)/sigma if sigma else None)


def comparison(books):
    summary = {k: dict(metrics(b["returns"]), trades=b["trades"]) for k, b in books.items()}
    ab = summary["ab"]
    for row in summary.values():
        row["delta_dd"] = row["max_dd"] - ab["max_dd"]
        row["delta_sharpe"] = (None if None in (row["sharpe"], ab["sharpe"])
                               else row["sharpe"] - ab["sharpe"])
    return summary


def infer(books, summary):
    matrix = list(zip(*(books[k]["returns"] for k in TRIALS), strict=True))
    counts = [books[k]["trades"] for k in TRIALS]
    risk = pbo(matrix)
    benchmark = books["ab"]["returns"]
    if min(counts) < 15 or len(matrix) < 160:
        joint = primary = stats.SHORT
    elif isinstance(risk, str) or any(row["sharpe"] is None for row in summary.values()):
        joint = primary = stats.FLAT
    else:
        joint = spa(matrix, benchmark, n_trades=counts)
        overlay = books["overlay"]
        primary = (joint if isinstance(joint, str) else
                   spa(list(zip(overlay["returns"])), benchmark, n_trades=overlay["trades"]))
        if isinstance(primary, str):
            joint = primary
    delta = summary["overlay"]
    ok = (isinstance(risk, float) and risk < .5 and
          all(isinstance(x, dict) and x["spa"] <= .05 and x["reality_check"] <= .05
              for x in (joint, primary)) and delta["delta_sharpe"] is not None and
          delta["delta_sharpe"] > 0 and delta["delta_dd"] < 0)
    return dict(pbo=risk, family=joint, overlay=primary, passed=ok)


def regime(prices):
    closes = prices[2][BTC]
    for day in range(PREFIX, len(closes)):
        change = closes[day-1]/closes[day-31]-1
        yield "bull" if change > .05 else "bear" if change < -.05 else "sideways"


def correlation(a, b):
    if min(a) == max(a) or min(b) == max(b):
        return None
    return statistics.correlation(a, b)


def score(paths, start):
    prices = rotation._prices(daily(paths, start))
    labels = list(regime(prices))
    runs = {}
    for multiple, bp in enumerate(PROTOCOL["slippage_bps"], 1):
        books = books_for(prices, paths[BTC], bp)
        summary = comparison(books)
        returns = {k: b["returns"] for k, b in books.items()}
        slices = {label: {k: metrics([r for r, tag in zip(series, labels, strict=True)
                                     if tag == label]) for k, series in returns.items()}
                  for label in ("bull", "bear", "sideways")}
        corr = {a: {b: correlation(x, y) for b, y in returns.items()} for a, x in returns.items()}
        runs[f"{multiple}x"] = dict(slippage_bps=bp, summary=summary, regimes=slices,
                                   correlation=corr, tests=infer(books, summary),
                                   daily_returns_sha256=digest(returns))
    return dict(first_scored=prices[0][PREFIX], last_scored=prices[0][-1],
                days=len(labels), warmup_sha256=digest({s: v[:PREFIX*24] for s, v in paths.items()}),
                holdout_sha256=digest({s: v[PREFIX*24:] for s, v in paths.items()}),
                runs=runs, passed=all(row["tests"]["passed"] for row in runs.values()))


def interpolate(tape):
    bars = []
    for day in tape:
        for left, right in (("o", "l"), ("l", "h"), ("h", "c")):
            start, end = day[left], day[right]
            o = start
            for i in range(1, 9):
                c = end if i == 8 else start + (end-start)*i/8
                bars.append((o, max(o, c), min(o, c), c))
                o = c
    return bars


def crises():
    cfg = PROTOCOL["stress"]
    results = {}
    for scenario in cfg["scenarios"]:
        tape = stress.generate(scenario, seed=cfg["seed"], symbol=BTC)
        record = dict(provenance=stress.TAG, tape_sha256=digest(tape), bars=len(tape))
        results[scenario] = record
        if scenario in ("outage", "stale"):
            record.update(status="WITHHELD", runs=None,
                          stale_hours=sum(row["stale"] for row in tape),
                          missing_hours=1+(lake.parse(tape[-1]["t"])-lake.parse(tape[0]["t"]))
                          // timedelta(hours=1)-len(tape))
            continue
        paths = partition(len(tape), cfg["context_seed"], dict.fromkeys(lake.SYMBOLS, 100.))
        paths[BTC] = interpolate(tape)
        prices = rotation._prices(daily(paths, tape[0]["t"]))
        record.update(status="SYNTHETIC_PATH", panel_sha256=digest(paths), runs={})
        for multiple, bp in enumerate(PROTOCOL["slippage_bps"], 1):
            cost = bp + (22.5 if scenario == "spread" else 0)
            books = books_for(prices, paths[BTC], cost)
            record["runs"][f"{multiple}x"] = dict(slippage_bps=cost, summary=comparison(books))
    return results


def render(report):
    def fmt(x):
        return "undefined" if x is None else f"{x:.5f}" if isinstance(x, float) else str(x)

    def pair(result):
        if isinstance(result, str):
            return result
        return " / ".join(fmt(result[k]) for k in ("spa", "reality_check"))

    scored = report["scored"]
    lines = [
        "# Batch 4 | Synthetic ensemble campaign", "",
        f"**{report['verdict']}** · Four prespecified trials · One synthetic holdout evaluation", "",
        "No verified untouched six-asset historical panel was available. Historical metrics "
        "are withheld. This experiment measures behavior on generated data only. It cannot "
        "establish market edge or authorize promotion.", "",
        f"Protocol frozen in `{report['freeze_commit']}` before evaluation. "
        f"Protocol SHA-256 `{report['protocol_sha256']}`. "
        f"Input holdout SHA-256 `{scored['holdout_sha256']}`.", "",
        f"Scored {scored['days']} UTC days from {scored['first_scored']} through "
        f"{scored['last_scored']} after 152 warmup days. Dates are synthetic labels. "
        "Separate random streams generate warmup and holdout. Daily bars aggregate "
        "24 hourly bars. A shared Gaussian shock and independent coin shocks drive prices. "
        "No fitting or parameter search.", "",
        "BTC hourly v5 Donchian 24/12 uses the last completed hour and the next open. "
        "Weekly six-coin raw momentum rotation uses K=2 and buffer=1. AB follows the "
        "rotation engine's 50/50 BTC SMA and ETH breakout control. Mix starts with half "
        "in each candidate. Overlay starts with half in AB and a quarter each in hourly "
        "and rotation. Sleeves drift independently. All books pay 25 bp taker per side "
        "and 5/10/15 bp adverse slippage. Terminal holdings are marked, with no exit fee.", "",
        "## Daily results", "",
        "Net and maximum close drawdown are fractions. Sharpe uses sample deviation, "
        "zero cash yield and √365. Deltas subtract AB. Lower drawdown is better.", "",
        "| Cost | Book | Trades | Net | Sharpe | Max DD | Δ Sharpe | Δ DD |",
        "|---|---|---:|---:|---:|---:|---:|---:|"]
    for key, run in scored["runs"].items():
        for name, row in run["summary"].items():
            values = [row[k] for k in ("trades", "net", "sharpe", "max_dd", "delta_sharpe", "delta_dd")]
            lines.append(f"| {key} | {name} | " + " | ".join(map(fmt, values)) + " |")
    lines += ["", "## Prespecified gates", "", PROTOCOL["gate"], "",
              "All scored days enter CSCV and the paired tests against AB. Sensitivity "
              "tiers are required jointly. PBO is descriptive when trade counts are insufficient. No winner is selected.", "",
              "| Cost | PBO | Family SPA / RC | Overlay SPA / RC | Pass |", "|---|---:|---|---|---|"]
    for key, run in scored["runs"].items():
        t = run["tests"]
        lines.append(f"| {key} | {fmt(t['pbo'])} | {pair(t['family'])} | "
                     f"{pair(t['overlay'])} | {t['passed']} |")
    lines += ["", "## Conditional diagnostics", "", PROTOCOL["regime"],
              "Returns within each slice are concatenated in order, omitting other days. "
              "The JSON contains all slice metrics and per-tier Pearson matrices. Null "
              "indicates an undefined statistic or unavailable path.", "",
              "| Cost | Slice | Days | Overlay net | AB net | Overlay–AB correlation (all days) |",
              "|---|---|---:|---:|---:|---:|"]
    for key, run in scored["runs"].items():
        for label, s in run["regimes"].items():
            lines.append(f"| {key} | {label} | {s['ab']['days']} | {fmt(s['overlay']['net'])} | "
                         f"{fmt(s['ab']['net'])} | {fmt(run['correlation']['overlay']['ab'])} |")
    lines += ["", "## Separate synthetic stress paths", "", PROTOCOL["stress"]["design"],
              "The spread overlay is a whole-path cost sensitivity. No event-specific "
              "execution, partial fills or volume constraint is inferred. Drawdowns below "
              "measure daily closes over the full scored stress path, excluding warmup, "
              "and can miss within-day wicks.", "",
              "| Scenario | Cost | Overlay DD | AB DD | Overlay net |", "|---|---|---:|---:|---:|"]
    for scenario, record in report["stress"].items():
        if not record["runs"]:
            lines.append(f"| {scenario} | WITHHELD | — | — | — |")
        for key, row in (record["runs"] or {}).items():
            s = row["summary"]
            lines.append(f"| {scenario} | {key} | {fmt(s['overlay']['max_dd'])} | "
                         f"{fmt(s['ab']['max_dd'])} | {fmt(s['overlay']['net'])} |")
    lines += ["", "## Reproduction boundary", "",
              "The registered command is `python3 -m research.campaigns.batch4_ensemble --release`. "
              "It refuses an existing JSON or Markdown report. Preserve both files and "
              "the commit history. This is a local write-once guard, not a global ledger. "
              "Run `python3 -m unittest discover -s research/campaigns` for separate fixtures. "
              "The Python v5 subset was not compared with Go on this panel. No private "
              "tapes, provider reads, trading or paid calls were used.", ""]
    return "\n".join(lines)


def release():
    markdown = REPORT.with_suffix(".md")
    if digest(PROTOCOL) != PROTOCOL_SHA256 or len(TRIALS) != PROTOCOL["N_trials"]:
        raise ValueError("registration changed")
    if markdown.exists() or markdown.is_symlink():
        raise FileExistsError("campaign already reserved")
    # Keep the reservation on any failure. Never retry the holdout automatically.
    with REPORT.open("xb") as out:
        out.write(lake.encode(dict(status="RESERVED", protocol_sha256=digest(PROTOCOL))))
    paths = panel(PROTOCOL["warmup_seed"], PROTOCOL["holdout_seed"], PROTOCOL["scored_days"])
    scored = score(paths, PROTOCOL["start"])
    report = document(scored, crises())
    text = render(report)
    lake.write(REPORT, lake.encode(report))
    with markdown.open("x", encoding="utf-8") as out:
        out.write(text)


def document(scored, stress_results):
    return dict(schema="gelt.batch4.ensemble.v1", protocol=PROTOCOL, freeze_commit=FREEZE,
                  protocol_sha256=digest(PROTOCOL), script_sha256=lake.digest(Path(__file__).read_bytes()),
                  scored=scored, stress=stress_results, historical_metrics=None,
                  verdict="SYNTHETIC_GATE_PASS" if scored["passed"] else "SYNTHETIC_GATE_FAILED")


def main(argv=None):
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--release", action="store_true", help="reserve and score once")
    real_arguments(cli)
    args = cli.parse_args(argv)
    if real_requested(args):
        if args.release:
            cli.error("synthetic release and real replay are exclusive")
        run_real(args, "batch4-real-ensemble-report", WINDOW, real_ensemble)
    elif args.release:
        try:
            release()
        except FileExistsError:
            cli.error("existing report or reservation, refusing repeat evaluation")
    else:
        print(lake.encode(PROTOCOL).decode(), end="")


COINBASE_PIN = "84d6fa5c36614e1998e87ae9d4e3116ad6a889d543f67a90ecc17c321ece4761"
ALPACA_PIN = "28ac3f3623ed141dd5f89a3ab3c1389f26679d32c78d113cdc08955eb816b5d7"
PLAN_COMMIT = "455ca044b331ae10e6f7781d8517774a1d2ca954"
COSTS = {s: 30 if s in ("BTC/USD", "ETH/USD") else 55 for s in lake.SYMBOLS}
WINDOW = ("2024-05-26", "2024-10-25", "2025-10-25")


def real_arguments(cli):
    cli.add_argument("--lake", type=Path)
    cli.add_argument("--manifest-sha256")
    cli.add_argument("--out-dir", type=Path)


def real_requested(args):
    return any(v is not None for v in (args.lake, args.manifest_sha256, args.out_dir))


def verified(root, pin, provider):
    entries = lake.catalog(root)
    if digest(dict(schema_version=1, series=entries)) != pin:
        raise ValueError("unverified catalog")
    if set(entries) != {s+":"+f for s in lake.SYMBOLS for f in lake.STEPS}:
        raise ValueError("incomplete catalog")
    if lake.provenance(entries) != lake.PROVIDERS[provider]:
        raise ValueError("wrong provider")
    allowed = {"PASS"} if provider == "coinbase" else {"PASS", "GAP"}
    for key, audit in lake.audit(root, entries, datetime.now(lake.UTC)).items():
        if audit["status"] not in allowed:
            raise ValueError("invalid history: " + key)
    return entries


def concordance(rows, reference, threshold):
    # Iterate consecutive Coinbase slots. Never bridge an absent Alpaca close.
    other = {r["t"]: r["c"] for r in reference}
    differences, left, right = [], [], []
    prior = None
    for row in rows:
        a, b = row["c"], other.get(row["t"])
        if b is None:
            prior = None
            continue
        differences.append(abs(a/b-1)*10000)
        if prior:
            left.append(a/prior[0]-1)
            right.append(b/prior[1]-1)
        prior = a, b
    median = statistics.median(differences) if differences else None
    corr = correlation(left, right) if len(left) >= 2 else None
    ok = (len(differences) == len(rows) and corr is not None and corr >= .95
          and median <= threshold)
    return dict(matched=len(differences), expected=len(rows), pairs=len(left),
                median_bps=median, correlation=corr, passed=ok)


def inputs(root, window, frames):
    entries = verified(root, COINBASE_PIN, "coinbase")
    ref = root.parent / "real-lake"
    reference = verified(ref, ALPACA_PIN, "alpaca") if (ref/"manifest.json").exists() else {}
    data, checks = {}, {}
    start, end = (window[i]+"T00:00:00Z" for i in (0, 2))
    for frame in frames:
        data[frame] = {}
        count = (lake.parse(end)-lake.parse(start)) // lake.STEPS[frame]
        for symbol in lake.SYMBOLS:
            key = symbol+":"+frame
            rows = [r for r in lake.read(root, entries[key]) if start <= r["t"] < end]
            if len(rows) != count:
                raise ValueError("incomplete fixed window")
            data[frame][symbol] = rows
            other = lake.read(ref, reference[key]) if reference else []
            checks[key] = concordance(rows, other, COSTS[symbol])
    if "1Hour" in frames:
        # Also check the actual aggregated candles used for rotation and AB.
        paths = {s: [tuple(r[k] for k in "ohlc") for r in rows]
                 for s, rows in data["1Hour"].items()}
        for symbol, rows in daily(paths, start).items():
            other = lake.read(ref, reference[symbol+":1Day"]) if reference else []
            checks[symbol+":derived-day"] = concordance(rows, other, COSTS[symbol])
    return data, checks


def run_real(args, name, window, evaluate):
    if args.lake is None or args.out_dir is None or args.manifest_sha256 != COINBASE_PIN:
        raise ValueError("require frozen Coinbase pin, lake and output directory")
    if digest(PROTOCOL) != PROTOCOL_SHA256:
        raise ValueError("changed registration")
    args.out_dir.mkdir(parents=True, exist_ok=True)
    target = args.out_dir / (name+".json")
    doc = target.with_suffix(".md")
    if doc.exists() or doc.is_symlink():
        raise FileExistsError(doc)
    frames = ("1Day", "1Hour") if window == WINDOW else ("1Day",)
    data, checks = inputs(args.lake, window, frames)
    with target.open("xb") as stream:
        stream.write(lake.encode({"status": "RESERVED"}))
    result, lines = evaluate(data)
    passed = all(c["passed"] for c in checks.values())
    report = dict(schema="gelt."+name+".v1", evidence="RETROSPECTIVE", tier3_locked=True,
                  manifest_sha256=COINBASE_PIN, alpaca_sha256=ALPACA_PIN if any(
                      c["matched"] for c in checks.values()) else None,
                  freeze_commit=PLAN_COMMIT, window_utc=window, base_bps=COSTS,
                  concordance=checks, concordant=passed, qualification="NONE_QUALIFIED",
                  results=result)
    lines += ["", "## Venue agreement", "",
              "Matched UTC closes only. Missing observations break return pairs. "
              "Pass requires full coverage, correlation ≥0.95 and median absolute difference "
              "within the base cost. A dash means unavailable.", "",
              "| Series | Matched / expected | Return pairs | Correlation | Median bp | Pass |",
              "|---|---:|---:|---:|---:|---|"]
    def fmt(x):
        return "—" if x is None else f"{x:.5f}"

    for key, c in checks.items():
        lines.append(f"| {key} | {c['matched']} / {c['expected']} | {c['pairs']} | "
                     f"{fmt(c['correlation'])} | {fmt(c['median_bps'])} | {c['passed']} |")
    lines += ["", "Coinbase catalog `"+COINBASE_PIN+"`.",
              "Alpaca catalog `"+(report["alpaca_sha256"] or "unavailable")+"`.",
              "One-way model at 1× is 30 bp BTC/ETH and 55 bp elsewhere. Stresses multiply "
              "the entire charge. These are assumptions, not observed fills.",
              "Retrospective only. NONE_QUALIFIED. Tier 3 locked.", ""]
    with doc.open("x", encoding="utf-8") as stream:
        stream.write("\n".join(lines))
    lake.write(target, lake.encode(report))
    print(name, report["qualification"], digest(report))


def tiered_book(prices, method, multiple):
    # Same independent slots and decision dates as rotation._simulate.
    # A switch pays the outgoing asset's rate and the incoming asset's rate.
    dates, opens, closes = prices
    cfg = PROTOCOL["rotation"]
    held = [None, None]
    capital = [.5, .5]
    nav, trades, returns = 1., 0, []
    for day in range(PREFIX, len(dates)):
        target = held
        if method == "ab":
            target = rotation._ab(closes, day)
        elif (day-PREFIX) % cfg["period_days"] == 0:
            ranking = rotation.rank(closes, day, cfg["method"])
            target = rotation._slots(held, rotation.select(ranking, held, cfg["k"], cfg["buffer"]))
        for i, (old, new) in enumerate(zip(held, target, strict=True)):
            if old == new:
                continue
            if old:
                capital[i] *= opens[old][day]*(1-COSTS[old]*multiple/10000)
                trades += 1
            if new:
                capital[i] *= (1-COSTS[new]*multiple/10000)/opens[new][day]
                trades += 1
        held = target
        previous = nav
        nav = math.fsum(q*closes[s][day] if s else q for q, s in zip(capital, held))
        returns.append((nav-previous)/previous)
    return dict(returns=returns, trades=trades)


def real_ensemble(data):
    from research.campaigns.batch3_cross_asset import v4_gate
    paths = {s: [tuple(r[k] for k in "ohlc") for r in rows]
             for s, rows in data["1Hour"].items()}
    prices = rotation._prices(daily(paths, WINDOW[0]+"T00:00:00Z"))
    runs = {}
    lines = ["# Batch 4 · Historical ensemble", "",
             "Warmup began 2024-05-26. Scored 365 days from 2024-10-25 through 2025-10-24 UTC. "
             "341 days overlap Batch 3 validation and none overlap its holdout. "
             "Daily decisions use complete UTC days aggregated from hourly candles.", "",
             "| Stress | Book | Net | Sharpe | Max DD | Sides | DSR | Adjusted p |",
             "|---|---|---:|---:|---:|---:|---:|---:|"]
    def fmt(x):
        return "—" if x is None else f"{x:.4f}"

    for m in (1, 2, 3):
        books = {"hourly": hourly_book(paths[BTC], 0, COSTS[BTC]*m/10000),
                 "ab": tiered_book(prices, "ab", m), "rotation": tiered_book(prices, "raw", m)}
        for name in ("mix", "overlay"):
            books[name] = blend(books, TRIALS[name])
        summary = comparison(books)
        tests = infer(books, summary)
        hurdle = v4_gate.hurdle([v4_gate.sharpe(books[k]["returns"]) for k in TRIALS], 365)
        for name, row in summary.items():
            if name in TRIALS:
                row["dsr"], row["adjusted_p"] = v4_gate.inference(books[name]["returns"], hurdle, 4)

            lines.append(f"| {m}× | {name} | {row['net']:.2%} | {fmt(row['sharpe'])} | "
                         f"{row['max_dd']:.2%} | {row['trades']} | {fmt(row.get('dsr'))} | "
                         f"{fmt(row.get('adjusted_p'))} |")
        o = summary["overlay"]
        passed = (tests["passed"] and o["dsr"] is not None and o["dsr"] >= .95
                  and o["adjusted_p"] is not None and o["adjusted_p"] <= .05)
        runs[str(m)] = dict(summary=summary, tests=tests, hurdle=hurdle, statistical_pass=passed,
                            returns_sha256=digest({k: b["returns"] for k, b in books.items()}))
    lines += ["", "## Overlay tests", "",
              "Each row reports family PBO, then SPA and White reality check versus AB. "
              "The overlay must also improve Sharpe and drawdown at every cost.", ""]
    for m, run in runs.items():
        t = run["tests"]
        def pair(value):
            return value if isinstance(value, str) else f"{value['spa']:.4f} / {value['reality_check']:.4f}"
        lines.append(f"- {m}× PBO {t['pbo']}, family {pair(t['family'])}, overlay {pair(t['overlay'])}. "
                     f"Statistical pass {run['statistical_pass']}.")
    return runs, lines


if __name__ == "__main__":
    main()
