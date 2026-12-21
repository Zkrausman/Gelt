"""FLEET-532. Offline frozen adaptations, no extraction or optimization."""
import json
import os
import subprocess
import sys
import tempfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import paper_daily
from paper_daily import b, F
from v4_math import bridge, decisions, path
from v4_gate import hurdle, qualify, sharpe

PINS = {
    "public-sweep.jsonl": "11c817584f7ce9bad581e390b3e66301cb76957ac868f9d212fae20cb27c63b2",
    "public-sweep-batch2.jsonl": "c2c40384f9c31aa013a2a355febd7ffad4071f27d054564518dc09c16efe8c2a",
}
PRIOR = "92da814327a8b9b201f3b3446b5f5bb066fb9063d9ff5a30f209f768d19a02d9"
REPORT = "v4-corpus-qualification-report"
COSTS = (5, 10, 15)
GAPS = [
    "Bitstamp next open unavailable, Alpaca D−2 substitute",
    "No dated yield, conflicting exit prose and unresolved fill",
    "Unverified venue, initialization and fill",
    "XMR tape unavailable",
    "No dated yield or executable timing, seven-day calendar assumed",
    "No frozen pair, band, delay, holding period or T-bill tape",
    "Binary long mapping and prior high/low channels assumed",
    "No historical cash proxy or matched 10 bp exposure cost",
    "No verified exit or fill",
]


def packet(*signals, asset="BTC", stop=0):
    return dict(schema="crypto-rules/v4", venue="alpaca", symbol=asset+"/USD",
                timeframe="1d", position="LONG", cash="zero", stop_bp=stop,
                signals=[dict(kind=k, n=n, m=m) for k, n, m in signals])


def candidates():
    # Keys are one-based lines in the two digest-bound ledgers.
    result = {}
    for source, env in paper_daily.sources():
        p = env["packet"]
        name = p["kind"].upper()+str(p["fast"])+"/"+str(p["slow"])
        result[1 if source["source_id"] == "arXiv:2511.00665v1" else 5] = {
            name: packet((p["kind"]+"_cross", p["fast"], p["slow"]))}
    result[18] = {"RSI14 stop35": packet(("rsi14", 30, 55), stop=3500)}
    result[19] = {f"SMA {n}/{m}": packet(("sma", n, m))
                  for n, m in [(1, 50), (1, 150), (5, 150), (1, 200), (2, 200)]}
    result[20] = {f"ETH log {n}": packet(("log_ma_spread", n, 0), asset="ETH")
                  for n in (20, 50, 100, 150, 200)}
    result[22] = {f"BTC log {n}": packet(("log_ma_spread", n, 0))
                  for n in (7, 14, 28, 70, 140)}
    result[24] = {"Blend 8": packet(*[("sma", 1, n) for n in (50, 100, 200)],
                                     *[("momentum", n, 0) for n in (63, 126, 252)],
                                     ("channel", 20, 10), ("channel", 55, 20))}
    return result


def ledger(configs):
    rows = []
    for batch, (name, pin) in enumerate(PINS.items(), 1):
        raw = (HERE/name).read_bytes()
        if b.digest(raw) != pin:
            raise ValueError("ledger changed")
        for line, value in enumerate(raw.splitlines(), 1):
            source = json.loads(value)
            i = len(rows)+1
            gaps = [g for g in source["missing_primitives"] if g not in
                    ("daily_clock", "ma_pair", "cross_event")]
            reason = GAPS[line-1] if batch == 2 else ", ".join(gaps)
            if i in (1, 5):
                reason = "Venue transfer, author search unknown" if i == 1 else "Venue transfer, baseline only. Forecast excluded"
            rows.append(dict(batch=batch, line=line, source_id=source["source_id"],
                             title=source["title"], pdf_sha256=source["pdf_sha256"],
                             v3="TRANSFER" if i in (1, 5, 19) else "NOT_REPRESENTABLE",
                             v4="TRANSFER" if i in configs else "NOT_REPRESENTABLE",
                             native="NOT_PROVED", reason=reason, arms=list(configs.get(i, {}))))
    return rows


def tape(prices, symbol):
    # Modeled availability, not a vendor publication timestamp.
    return [dict(Symbol=symbol, Day=str(d), Known=str(d+2*b.DAY), Open=v["o"],
                 High=v["h"], Low=v["l"], Close=v["c"]) for d, v in prices.items()]


def evaluate(binary, config, bars, folds, costs):
    paths = {bp: [] for bp in costs}
    for f in folds:
        panel = bars[f["Warm"]:f["End"]]
        start = f["Test"]-f["Warm"]
        for bp in paths:
            if bp == costs[0] or config["stop_bp"]:
                steps = list(decisions(binary, config, panel, start, bp))
            paths[bp].extend(path(panel[start:], steps, bp))
    return paths


def run(binary, cache, embargo=7):
    configs = candidates()
    rows = ledger(configs)
    prior = (HERE.parents[1]/"docs/research/strategy-robustness-report.json").read_bytes()
    if b.digest(prior) != PRIOR:
        raise ValueError("robustness report changed")
    robustness = {r["rule"]: r["verdict"] for r in json.loads(prior)["rows"] if r["symbol"] == "BTC/USD"}
    gaps = []
    tapes = {s: tape(v, s) for s, v in b.load(cache, gaps).items()}
    if gaps:
        raise ValueError("incomplete tape")
    btc, eth = (tapes[s] for s in b.SYMBOLS)
    walk = dict(Days=len(btc), Fit=365, Embargo=embargo, Warm=254, Test=365)
    folds = bridge(binary, Walk=walk)
    controls = {"BTC SMA20/100": (packet(("sma", 20, 100)), btc),
                "ETH BRK150": (packet(("breakout", 150, 0), asset="ETH"), eth)}
    refs = {k: [float(r) for r, _ in evaluate(binary, p, bars, folds, (5,))[5]]
            for k, (p, bars) in controls.items()}
    refs["50/50"] = [(x+y)/2 for x, y in zip(*refs.values(), strict=True)]
    paths = {k: evaluate(binary, p, tapes[p["symbol"]], folds, COSTS)
             for group in configs.values() for k, p in group.items()}
    sharpes = [sharpe([float(r) for r, _ in v[5]]) for v in paths.values()]
    threshold = hurdle(sharpes, len(refs["50/50"]))
    results = {}
    for group in configs.values():
        for k, p in group.items():
            bars = tapes[p["symbol"]]
            labels = []
            for f in folds:
                for i in range(f["Test"], f["End"]):
                    ret = F(bars[i-2]["Close"])/F(bars[i-62]["Close"])-1
                    labels.append("bull" if ret > F(15, 100) else "bear" if ret < F(-15, 100) else "chop")
            results[k] = dict(packet=p, **qualify(paths[k], labels, refs, threshold, len(paths),
                                                  robustness.get(k), folds))
    boundaries = [{k: str(b.FIRST+i*b.DAY) for k, i in f.items()} for f in folds]
    counts = {key: {status: sum(r[key] == status for r in rows)
                    for status in ("TRANSFER", "NOT_REPRESENTABLE")} for key in ("v3", "v4")}
    return dict(counts=counts, schema="offline-corpus/v4", paid_llm_usd=0, dataset_sha256=b.PIN,
                ledgers=PINS, robustness_sha256=PRIOR, walk=walk, folds=boundaries,
                N_trials=len(paths), daily_sr_hurdle=round(threshold, 10), papers=rows, results=results)


def markdown(data):
    rows, scores = data["papers"], data["results"]
    counts = [sum(row[key] == "TRANSFER" for row in rows) for key in ("v3", "v4")]
    passed = sum(s["verdict"] == "PASS_RESEARCH_SCREEN" for s in scores.values())
    lines = ["# Daily paper qualification · research only", "",
             f"{len(rows)} papers screened, {counts[0]} → {counts[1]} transferable signals "
             f"(NOT_REPRESENTABLE {len(rows)-counts[0]} → {len(rows)-counts[1]}). "
             "All native claims remain NOT_PROVED. Paid LLM spend $0.", "",
             f"{passed} of {len(scores)} variants passed the retrospective screen. "
             "No optimization, rank or promotion. The v3 baseline includes v2 crossovers. "
             "With the same explicit zero carry, v3 also supports the Gerritsen SMA levels "
             "(2.2), beyond the two earlier transfers. No matched yield tape was supplied. "
             "V4 adds the RSI stop (2.1), log means (2.3 and 2.5) and blend (2.7).", "",
             "The [protocol](../specs/FLEET-532.md) defines the controls and thresholds. "
             f"N_trials = {data['N_trials']} within this sweep only. Earlier searches and author trials "
             "are outside this count. The [JSON](v4-corpus-qualification-report.json) includes "
             "packet definitions, fold dates, regime returns, correlations and rejection codes.", "",
             "|Batch.line|Source|v3|v4|Transfer limits or remaining gaps|", "|---|---|---|---|---|"]
    for r in rows:
        lines.append(f"|{r['batch']}.{r['line']}|{r['source_id']}|{r['v3']}|{r['v4']}|{r['reason']}|")
    lines += ["", "## Out-of-sample windows on reused history", "",
              "Net percentages include 25 bp per side and 5 / 10 / 15 bp adverse slippage. "
              "Turnover is annual gross traded NAV. DSR is a probability. "
              "BTC SMA7/21 also carries the [prior fragility veto](strategy-robustness-report.md).", "",
              "|Variant|Net %|Turnover|DSR|Verdict|Reasons|", "|---|---:|---:|---:|---|---|"]
    for name in (k for row in rows for k in row["arms"]):
        s = scores[name]
        net = " / ".join(format(b.decimal(F(s["net_by_slip_bp"][str(bp)])*100), ".2f") for bp in COSTS)
        lines.append(f"|{name}|{net}|{s['annual_turnover']}|{s['dsr']}|{s['verdict']}|{', '.join(s['reasons'])}|")
    return "\n".join(lines)+"\n"


def main(cache, out):
    with tempfile.TemporaryDirectory() as tmp:
        binary = Path(tmp)/"v4"
        subprocess.run(["go", "build", "-mod=readonly", "-buildvcs=false", "-o", binary,
                        "./research/intake/v4"], check=True,
                       env=dict(os.environ, GOPROXY="off", GOWORK="off", GOFLAGS="-p=2", GOMAXPROCS="2"))
        data = run(binary, cache)
    out.mkdir(mode=0o700)
    (out/(REPORT+".md")).write_text(markdown(data))
    (out/(REPORT+".json")).write_text(json.dumps(data, sort_keys=True, indent=2, allow_nan=False)+"\n")


if __name__ == "__main__":
    main(*map(Path, sys.argv[1:]))
