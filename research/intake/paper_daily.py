"""Frozen FLEET-523 BTC transfers. Run offline from the checkout root."""
from datetime import date
from fractions import Fraction as F
import json
import os
import re
from pathlib import Path
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
sys.path[:0] = [str(HERE), str(HERE.parents[1] / "pkg/backtest/benchmark519")]
import batch
import benchmark as b
import harness

# Freeze both the translation and the citation before any scoring.
PINS = {
    "2511.00665v1": "40f91b05c06a8a6305658e954d8b28126e9888ea8cc347add2bf1292fbf3289a",
    "2206.00648v2": "5cf536a916e19b66d0a06baba2a3bc55f7b0ff96534b8fb0ca5e41d072a2efc2",
}
FOLDS = [(date(y, 1, 1), min(date(y, 12, 31), b.LAST)) for y in range(2022, 2027)]
CONTROLS = ("hold", "brk150", "sma")


def sources():
    ledger = {}
    for line in (HERE / "public-sweep.jsonl").read_bytes().splitlines():
        row = batch.decode(line)
        harness.trace_line(row)
        ledger[row["source_id"]] = row
    for key, pin in PINS.items():
        raw = batch.load(HERE / "packets" / (key + ".json"))
        env = batch.decode(raw)
        source = ledger["arXiv:" + key]
        if batch.digest(raw) != pin or any(env[k] != source[k] for k in
                ("source_id", "source_url", "pdf_sha256", "version_date", "pinpoint")):
            raise ValueError("changed paper packet or citation")
        yield source, env


def signals(packet, bars):
    # Independent rational oracle, including pre-fold target state. At D
    # the most recent eligible close is D-2. Never round a decimal to float.
    fast, slow = packet["fast"], packet["slow"]
    means = {}
    closes = []
    previous = None
    long = False
    for i, bar in enumerate(bars[:-2]):
        closes.append(F(bar["Close"]))
        for n in (fast, slow):
            if len(closes) < n:
                continue
            if packet["kind"] == "ema" and n in means:
                means[n] += (closes[-1] - means[n]) * F(2, n+1)
            else:
                means[n] = sum(closes[-n:]) / n
        if slow not in means:
            continue
        spread = means[fast] - means[slow]
        if previous is not None:
            enter, exit_long = previous <= 0 < spread, previous >= 0 > spread
            long = enter or (long and not exit_long)
            if i+2 >= 152:
                yield dict(Ready=True, Enter=enter, Exit=exit_long, Long=long)
        previous = spread


def replay(binary, packet, bars, bp):
    request = dict(Packet=packet, Bars=bars, Slip=bp)
    result = subprocess.run([binary], input=harness.encode(request), stdout=subprocess.PIPE,
                            check=True, timeout=30)
    steps = json.loads(result.stdout)
    cash, units, prior = F(10000), F(0), F(10000)
    path = []
    for i, decision, step in zip(range(152, len(bars)), signals(packet, bars), steps, strict=True):
        if step["Day"] != bars[i]["Day"] or step["Decision"] != decision:
            raise ValueError("crossing mismatch")
        slip = F(bp, 10000)
        cash, units, turnover = b.trade(cash, units, F(bars[i]["Open"]), F(decision["Long"]), slip)
        if (cash, units) != (F(step["OpenCash"]), F(step["OpenBTC"])):
            raise ValueError("opening balance mismatch")
        close = F(bars[i]["Close"])
        if i == len(bars)-1:
            cash, units, final = b.trade(cash, units, close, F(0), slip)
            turnover += final
        if (cash, units) != (F(step["Cash"]), F(step["BTC"])):
            raise ValueError("closing balance mismatch")
        equity = cash + units*close
        path.append((equity/prior - 1, turnover))
        prior = equity
    return path


def trace(source, env):
    packet = env["packet"]
    # Check the common asset, cadence and longest MA window only. No
    # paper-specific dated trade, turnover ceiling or drawdown guarantee.
    expected = dict(asset="BTC", timeframe="1d",
                    lookback_bars={"arXiv:2511.00665v1": 95, "arXiv:2206.00648v2": 21}[source["source_id"]])
    observed = dict(asset=packet["symbol"].split("/")[0], timeframe=packet["timeframe"],
                    lookback_bars=packet["slow"])
    check = harness.check_claims(expected, observed)
    if check["failed"]:
        raise ValueError("source mismatch")
    return dict(source_id=source["source_id"], paper_excerpt=source["paper_excerpt"],
                prompt_version="public-daily-transfer-v2", attempt=1, cost_usd=0,
                final_output_or_not_representable=env, compiler_or_verifier_error=None,
                claim_check_result=check, final_status="COMPILED_TRANSFER", rank=None,
                dataset=b.PIN, replay="DAILY_RESEARCH_ONLY", qualification="NOT_PROVED",
                training_eligibility="UNVERIFIED")


def trace_line(row):
    # Closed set of reviewed real sources. Keep fixture and public-v1
    # validation unchanged. Reject even type changes such as false for 0.
    encoded = harness.encode(row)
    if encoded not in [harness.encode(trace(s, e)) for s, e in sources()]:
        raise ValueError("invalid daily trace")
    return encoded + b"\n"


def compare(binary, datasets, packets):
    for symbol, prices in datasets.items():
        for bp in (5, 10):
            combined = {}
            for start, end in FOLDS:
                panel = b.fold(prices, start, end, F(bp, 10000))
                if panel is None:
                    raise ValueError("missing fold")
                paths = {name: panel[b.RULES.index(name)] for name in CONTROLS}
                if symbol == "BTC/USD":
                    bars = [dict(Day=b.stamp(d), Open=prices[d]["o"], Close=prices[d]["c"])
                            for d in (start+i*b.DAY for i in range(-152, (end-start).days+1))]
                    for source, env in packets:
                        daily = replay(binary, env["packet"], bars, bp)
                        paths[source["source_id"]] = [(control[0], r, t) for control, (r, t)
                                                        in zip(paths["hold"], daily, strict=True)]
                for name, path in paths.items():
                    combined.setdefault(name, []).extend(path)
                yield from summarize(symbol, bp, start, end, paths)
            yield from summarize(symbol, bp, FOLDS[0][0], b.LAST, combined)


def summarize(symbol, bp, start, end, paths):
    hold = None
    for name, path in paths.items():
        wealth, stats = b.summarize(path, start)
        del stats["curve"]
        if name == "hold":
            hold = wealth
        outcome = "beat" if wealth > hold else "lose" if wealth < hold else "tie"
        yield dict(strategy_id=name, symbol=symbol, fee_tier=f"taker25-slip{bp}",
                   oos_start=b.stamp(start), oos_end=b.stamp(end+b.DAY), outcome=outcome,
                   qualification="NOT_PROVED", rank=None, **stats)


def metric(value):
    return isinstance(value, str) and re.fullmatch(r"-?[0-9]+[.][0-9]{12}", value)


def validate(board):
    expected = {(s, f"taker25-slip{bp}", b.stamp(a), b.stamp(z+b.DAY), name)
                for s in b.SYMBOLS for bp in (5, 10)
                for a, z in [*FOLDS, (FOLDS[0][0], b.LAST)]
                for name in [*CONTROLS, *(["arXiv:"+k for k in PINS] if s == "BTC/USD" else [])]}
    if board != dict(schema="daily-transfer/v1", dataset_sha256=b.PIN, rows=board["rows"]):
        raise ValueError("invalid board")
    for row in board["rows"]:
        key = ("symbol", "fee_tier", "oos_start", "oos_end", "strategy_id")
        identity = tuple(row[k] for k in key)
        days = (date.fromisoformat(identity[3][:10])-date.fromisoformat(identity[2][:10])).days
        if (identity not in expected or row["rank"] is not None or row["qualification"] != "NOT_PROVED"
                or row["outcome"] not in ("beat", "lose", "tie")
                or set(row) != {*key, *b.METRICS, "rank", "qualification", "outcome", "regimes"}
                or [g["regime"] for g in row["regimes"]] != ["bull", "bear", "chop"]
                or sum(g["sample_count"] for g in row["regimes"]) != days):
            raise ValueError("invalid comparison")
        for g in row["regimes"]:
            count = g["sample_count"]
            if (set(g) != {"regime", "sample_count", "net_return"}
                    or type(count) is not int or count < 0
                    or not (metric(g["net_return"]) if count else g["net_return"] is None)):
                raise ValueError("invalid regime")
        for field in b.METRICS:
            if not metric(row[field]) and not (field == "sharpe" and row[field] is None):
                raise ValueError("invalid metric")
        expected.remove(identity)
    if expected:
        raise ValueError("incomplete board")


def main(cache, out):
    packets = list(sources())
    gaps = []
    datasets = b.load(cache, gaps)
    if gaps:
        raise ValueError("incomplete pinned history")
    with tempfile.TemporaryDirectory() as tmp:
        binary = Path(tmp) / "daily"
        subprocess.run(["go", "build", "-mod=readonly", "-buildvcs=false", "-o", binary,
                        "./research/intake/daily"], check=True, env=dict(os.environ, GOPROXY="off",
                        GOWORK="off", GOTOOLCHAIN="local", GOFLAGS="-p=2", GOMAXPROCS="2"))
        rows = list(compare(binary, datasets, packets))
    board = dict(schema="daily-transfer/v1", dataset_sha256=b.PIN, rows=rows)
    validate(board)
    traces = b"".join(trace_line(trace(s, e)) for s, e in packets)
    out.mkdir(mode=0o700)
    (out / "leaderboard.json").write_bytes(harness.encode(board) + b"\n")
    (out / "traces.jsonl").write_bytes(traces)


if __name__ == "__main__":
    main(*map(Path, sys.argv[1:]))
