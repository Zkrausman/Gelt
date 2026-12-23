"""Frozen descriptive Batch 11. No input overrides or network."""
from contextlib import ExitStack
from fractions import Fraction as F
import json
from math import isqrt
import os
import stat
import sys

from research.campaigns import batch9_barbell_500_trainval as b

ETF = ("defensive60", "defensive120")
CRYPTO = ("ema20_50", "vol40")
COSTS = (1, 2, 3)
require = b.require


PINS = {
    "coinbase": (
        "ecfef6fe9bbc2fdce94339073b2fecd17b0f793f0cfc8cd4a1d1009f05754733",
        {"BTC/USD": "57ccef409a64235891e052459dbe2a8d82ab263555d9671b78d44fb3ff7f7a6a",
         "ETH/USD": "f3dd92cc859d4008c97677435c5578faeeaef6055b48781a026c225797e3992a"}),
    "alpaca": (
        "af5b81babbdb13bccfdcda77f7bae2de7fa53c7df53c89840736c44950baef07",
        {"BTC/USD": "95eae46296d94f13b502e3a7f0683f721620631582bba431aae44c74f5b8f9d8",
         "ETH/USD": "b75d587e3216ae5d890131bff4b8322424271389efb9c21df13a65748407e085"}),
}


def private(info, directory=False):
    kind = stat.S_ISDIR(info.st_mode) if directory else (
        stat.S_ISREG(info.st_mode) and info.st_nlink == 1)
    require(kind and info.st_uid == os.getuid() and
            stat.S_IMODE(info.st_mode) == (0o700 if directory else 0o600), "unsafe cache mode")


def crypto_header(root, venue):
    pin, payloads = PINS[venue]
    doc = b.b8.decode(b.b8.p.read(root / "manifest.json", 1 << 20))
    meta = doc["manifest"]
    require(set(doc) == {"manifest", "sha256"} and doc["sha256"] == pin == b.identity(meta)
            and meta["schema"] == "gelt.train-val-airlocked.v1" and meta["venue"] == venue
            and meta["source_manifest_sha256"] == b.b7.PINS[f"trainval-{venue}-1d"][0]
            and meta["start"] == b.START and meta["start_utc"] == "2023-03-05T00:00:00Z"
            and meta["validation"] == 1749945600 and meta["trainval"] == payloads
            and meta["counts"] == dict.fromkeys(b.b7.PAIR, 921), "crypto provenance")
    b.b8.etf.inventory(root, {"manifest.json"} | {p+".json" for p in payloads.values()})
    return meta


def inputs():
    """Authenticate all three headers and file modes before any bar reads."""
    with ExitStack() as stack:
        checked = {}
        for name in ("macro", *b.VENUES):
            folder = b.b8.MACRO if name == "macro" else f"trainval-{name}-1d-pre20250911"
            root = stack.enter_context(b.b7.directory(b.b7.BASE / folder))
            private(root.stat(), directory=True)
            private((root / "manifest.json").lstat())
            meta = b.b8.macro_header(root) if name == "macro" else crypto_header(root, name)
            require(meta["end"] == b.END and meta["end_exclusive_utc"] == "2025-09-11T00:00:00Z"
                    and meta["timeframe"] == "1d" and meta["holdout_materialized"] is False,
                    "cutoff or holdout mismatch")
            for pin in meta["trainval"].values():
                private((root / (pin+".json")).lstat())
            checked[name] = root, meta
        macro = b.b8.macro(*checked["macro"])
        panels = {}
        for venue in b.VENUES:
            panel = b.b7.crypto(*checked[venue])
            require(set(panel) == set(b.b7.PAIR) and all(
                tuple(r["ts"] for r in rows) == b.DATES for rows in panel.values()), "crypto gap")
            panels[venue] = panel
        return macro, panels


def run():
    report = campaign(*inputs())
    report["inputs"] = {"macro": {"manifest_sha256": b.b8.PIN}}
    for venue, (manifest, payloads) in PINS.items():
        report["inputs"][venue] = dict(manifest_sha256=manifest, trainval=payloads,
                                       bars_per_symbol=921, gaps=0, at_or_after_cutoff=0)
    return report


def defensive(closes, i, offset, held, length):
    if offset % 5 or i < 200:
        return held
    spy = closes["SPY"]
    if 200 * spy[i-1] >= sum(spy[i-200:i]):
        return b.b8.choose(closes, i, offset, held, 120, 0, False)
    scores = {s: closes[s][i-1] / closes[s][i-1-length] for s in ("GLD", "TLT")}
    return strongest(scores, 1)


def strongest(scores, threshold):
    best = min(scores, key=lambda s: (-scores[s], s))
    return best if scores[best] > threshold else None


def variance(total, squares, n):
    return (n * squares - total * total) / (n * n)


def indicators(values, kind):
    """Element i uses exactly i completed closes."""
    result = [F(0)]
    fast = slow = values[0]
    total = squares = F(0)
    returns = []
    for j, close in enumerate(values):
        score = F(0)
        if kind == "ema20_50":
            fast += 2 * (close-fast) / 21
            slow += 2 * (close-slow) / 51
            if j >= 49:
                score = fast / slow
        elif j:
            r = close / values[j-1] - 1
            returns.append(r)
            total += r
            squares += r*r
            if j >= 40:
                recent = returns[-40:]
                if variance(sum(recent), sum(x*x for x in recent), 40) <= variance(total, squares, j):
                    score = close / values[j-40]
        result.append(score)
    return result


def trend(scores, held, ema):
    if held:
        keep = scores[held] >= F(19, 20) if ema else scores[held] > 1
        return held if keep else None
    return strongest(scores, F(21, 20) if ema else 1)


def prepare(panel, kind, dates):
    spot = kind in CRYPTO
    calendar = [r["ts"] for r in next(iter(panel.values()))]
    index = {t: i for i, t in enumerate(calendar)}
    require(kind in ETF + CRYPTO and dates[-1] < b.END and dates[-1] in index
            and tuple(dates) == tuple(range(dates[0], dates[-1]+b.DAY, b.DAY))
            and panel.keys() == (set(b.b7.PAIR) if spot else b.b8.FUNDS)
            and calendar == sorted(set(calendar)) and calendar[-1] <= dates[-1]
            and all([r["ts"] for r in rows] == calendar for rows in panel.values())
            and (not spot or tuple(calendar) == tuple(dates)), "panel mismatch")
    closes = {s: [F(r["c"]) for r in rows] for s, rows in panel.items()}
    if spot:
        scores = {s: indicators(v, kind) for s, v in closes.items()}

        def choose(i, held):
            return trend({s: v[i] for s, v in scores.items()}, held, kind == "ema20_50")
    else:
        anchor = next(i for i, t in enumerate(calendar) if b.b8.year(t) == 2021)

        def choose(i, held):
            return defensive(closes, i, i-anchor, held, 60 if kind == ETF[0] else 120)
    return index, choose


def replay(panel, dates, index, choose, spot, stress):
    entry, exit_cost, floor, band = (15, 25, 150, 50) if spot else (5, 5, 100, 25)
    buy, sell = F(stress*entry, 10000), F(stress*exit_cost, 10000)
    cash = mark = F(450)
    units = fees = F(0)
    held = None
    marks, signals, exits, trips = [], [], [], []
    sides = 0
    for ts in dates:
        if ts in index:
            i = index[ts]
            wanted = None if ts == dates[-1] else choose(i, held)
            gross = units * F(panel[held][i]["o"]) if held else F(0)
            before = cash + gross
            cost = F(0)
            if held and wanted != held:
                require(i > entered and gross >= 10, "invalid exit")
                cost = gross * sell
                cash += gross - cost
                trips.append((gross-cost)/spent - 1)
                exits.append(ts)
                held = None
                sides += 1
            if wanted and not held:
                size = b.b7.buy(cash, 450, buy, floor, band)
                if size:
                    spent = size * (1+buy)
                    cash -= spent
                    cost += size * buy
                    units = size / F(panel[wanted][i]["o"])
                    held, entered = wanted, i
                    sides += 1
            mark = cash + (units * F(panel[held][i]["o"]) if held else 0)
            require(cash >= 0 and mark + cost == before, "ledger imbalance")
            fees += cost
        marks.append(mark+50)
        signals.append(held)
    require(held is None and sides == 2*len(trips), "unclosed book")
    annual = F(len(exits)*365, len(dates)-1)
    rolling = max((sum(t <= u < t+365*b.DAY for u in exits) for t in exits), default=0)
    mean = 10000*sum(trips, F(0))/len(trips) if trips else None
    row = b.audit(marks, dates)
    row.update(stress=stress, sides=sides, fees_usd=str(fees), dust=0, trips=len(trips),
               annualized=str(annual), rolling365=rolling, mean_bps=str(mean) if trips else None,
               turnover_ok=max(annual, rolling) <= 25 if spot else None,
               expectancy_ok=mean is not None and mean >= 150 if spot and stress == 2 else None)
    return row, marks, signals


def pearson(x, y):
    """Return display and lossless signed radical, without decimal digit limits."""
    n = len(x)
    require(n == len(y) and n > 0, "unaligned correlation")
    _, _, a, c, aa, cc, ac = b.moments(x, y)
    cov = n*ac - a*c
    product = (n*aa-a*a) * (n*cc-c*c)
    if not product:
        return None, None, None
    magnitude = isqrt(cov*cov*b.SCALE*b.SCALE // product)
    exact = dict(numerator_hex=hex(cov), radicand_hex=hex(product))
    below = cov < 0 or 400*cov*cov < 81*product
    return b.decimal(-magnitude if cov < 0 else magnitude), exact, below


def compare_lead(marks, lead):
    daily, daily_exact, _ = pearson(b.returns(marks), b.returns(lead))
    dd, dd_exact, below = pearson(b.losses(marks), b.losses(lead))
    return dict(daily=daily, drawdown=dd, below_045=below,
                daily_exact=daily_exact, drawdown_exact=dd_exact)


def campaign(macro, panels, dates=b.DATES):
    require(tuple(panels) == b.VENUES, "incomplete venues")
    leads = {}
    for stress in COSTS:
        etf = b.sleeve(macro, 225, stress, False, dates)[0]
        for venue, panel in panels.items():
            crypto = b.sleeve(panel, 225, stress, True, dates)[0]
            leads[venue, stress] = [50+x+y for x, y in zip(etf, crypto, strict=True)]
    report = dict(status="NOT_QUALIFIED", scope="Train+Val", tier3_locked=True,
                  holdout_accessed=False, paid_usd=0, owner_btc_excluded="0.000207247",
                  initial_usd=500, reserve_usd=50, start=b.iso(dates[0]), days=len(dates),
                  end_exclusive=b.iso(dates[-1]+b.DAY), candidates={},
                  lead={v: [b.audit(leads[v, k], dates)["percent"] for k in COSTS]
                        for v in panels})
    for kind in ETF + CRYPTO:
        spot = kind in CRYPTO
        books = {}
        base, paired = [], [[] for _ in COSTS]
        for name, panel in (panels if spot else {"macro": macro}).items():
            index, choose = prepare(panel, kind, dates)
            books[name] = []
            for k, stress in enumerate(COSTS):
                row, marks, signals = replay(panel, dates, index, choose, spot, stress)
                row["vs_lead"] = {v: compare_lead(marks, leads[v, stress])
                                  for v in panels if not spot or v == name} or None
                books[name].append(row)
                if spot:
                    paired[k].append(b.returns(marks))
                    if stress == 1:
                        base.append((marks, signals, row["sides"]))
        report["candidates"][kind] = dict(books=books or None,
                                          concordance=b.compare(*base, paired) if base else None)
    return report


if __name__ == "__main__":
    sys.addaudithook(b.offline)
    print(json.dumps(run(), allow_nan=False, sort_keys=True))
