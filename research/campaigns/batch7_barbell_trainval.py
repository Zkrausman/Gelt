"""Batch 7. Offline only. Run via python3 -m research.campaigns.batch7_barbell_trainval."""
from contextlib import ExitStack, contextmanager
from fractions import Fraction as F
import json
import os
from pathlib import Path
import sys

from research.datalake import alpaca_etf as etf
from research.factory import projection as p
from research.factory.ledger import decode, digest, identity
from research.factory.screener import concordance, corr

BASE = Path("/home/zack/.local/share/gelt-datalake")
PINS = {
    "trainval-etf-8-1d": ("4852d212e2975910d3b856be81fe7e913b497c5c6ae073bae39e15075bc9f5a5",
                          "3788b2e487a350fd345b50b0f6a182f6895d2e441b45078d2193b35eedba0a4b"),
    "trainval-coinbase-1d": ("2402bc607d1d21e678111ba6affb6b005c08e500566831cb7e02db11b4eb84a9",
                             "36a8220123207f8a96fc051a54f7f5c356cd3b0b3d34572d292f2b1858c01e25"),
    "trainval-alpaca-1d": ("0381a55af509f3976d4e2d0c58dfc00e2369294a8c800ce3eddd6ac3ad2bee84",
                           "9a422817a6eff709a611d33538f6637efa4cac31b68ee345b4e31bf9d47c215c"),
}
CALENDAR = "ac2e84fc86d08eaf9df52c8cbc49d2ceb8dabd9c41ff3f7f36410f589c21a045"
PAIR = ("BTC/USD", "ETH/USD")
PANEL = set(PAIR) | {"AVAX/USD", "LINK/USD", "LTC/USD", "SOL/USD"}


def require(ok, message):
    if not ok:
        raise ValueError(message)


@contextmanager
def directory(path):
    """Anchor Linux reads to the checked directory, refusing links at every level."""
    require(path.is_absolute() and ".." not in path.parts, "invalid root")
    with ExitStack() as stack:
        fd = None
        for part in path.parts:
            fd = os.open(part, os.O_DIRECTORY | os.O_NOFOLLOW | os.O_RDONLY, dir_fd=fd)
            stack.callback(os.close, fd)
        yield Path("/proc/self/fd") / str(fd)


def header(root, venue, pin, source):
    if venue == etf.VENUE:
        m = p.header(root, pin, venue, source_pin=source, calendar_pin=CALENDAR)
        require(not m["synthetic"] and len(m["sessions"]) == 486 and
                (m["start"], m["validation"], m["end"]) == (1721692800, 1767571200, 1782864000),
                "ETF calendar mismatch")
        return m
    doc = decode(p.read(root / "manifest.json", 1 << 20))
    m = doc["manifest"]
    require(set(doc) == {"manifest", "sha256"} and doc["sha256"] == pin == identity(m)
            and m["source_sha256"] == source, "crypto pin mismatch")
    counts = dict.fromkeys(PANEL, 1111)
    if venue == "alpaca":
        counts["SOL/USD"] = 693
    objects = m["trainval"]
    require(m["schema"] == "gelt.train-val-airlocked.v1" and m["venue"] == venue
            and m["timeframe"] == "1d" and m["counts"] == counts and objects.keys() == PANEL
            and (m["start"], m["validation"], m["end"]) == (1677974400, 1749945600, 1773964800)
            and all(p.SHA.fullmatch(v) for v in objects.values()) and len(set(objects.values())) == 6,
            "crypto prefix mismatch")
    etf.inventory(root, {"manifest.json"} | {v + ".json" for v in objects.values()})
    return m


def crypto(root, m):
    result = {}
    for symbol, pin in m["trainval"].items():
        raw = p.read(root / (pin + ".json"), 8 << 20)
        require(digest(raw) == pin, "payload mismatch")
        obj = decode(raw)
        rows = obj["bars"]
        require(obj["symbol"] == symbol and len(rows) == m["counts"][symbol], "series mismatch")
        last = m["start"] - p.DAY
        for row in rows:
            ts = row["ts"]
            require(type(ts) is int and last < ts < m["end"] and ts % p.DAY == 0
                    and all(p.PRICE.fullmatch(row[k]) for k in "ohlc"), "invalid crypto bar")
            o, h, low, c = (F(row[k]) for k in "ohlc")
            require(0 < low <= min(o, c) <= max(o, c) <= h, "invalid OHLC")
            last = ts
        if symbol in PAIR:
            result[symbol] = rows
    return result


def inputs():
    with ExitStack() as stack:
        checked = []
        for (name, pins), venue in zip(PINS.items(), (etf.VENUE, "coinbase", "alpaca"), strict=True):
            root = stack.enter_context(directory(BASE / name))
            checked.append((root, header(root, venue, *pins)))
        # Authenticate all three inventories before decoding the first bar.
        # Consumers recheck the bytes they decode, including after preflight.
        for directory_root, meta in checked:
            for pin in meta["trainval"].values():
                raw = p.read(directory_root / (pin + ".json"), 8 << 20)
                require(digest(raw) == pin, "payload mismatch during preflight")
        (root, m), primary, secondary = checked
        return (p.load(root, m, etf.SYMBOLS), m["validation"],
                crypto(*primary), crypto(*secondary), primary[1]["validation"])


def adjacent(rows, start):
    return {b["ts"]: F(b["c"]) / F(a["c"]) - 1 for a, b in zip(rows, rows[1:])
            if a["ts"] >= start and b["ts"] - a["ts"] == p.DAY}


def overlap(primary, secondary, start):
    result = {}
    common = None
    for symbol in PAIR:
        a, b = (adjacent(panel[symbol], start) for panel in (primary, secondary))
        dates = sorted(a.keys() & b.keys())
        common = set(dates) if common is None else common.intersection(dates)
        r = corr([float(a[t]) for t in dates], [float(b[t]) for t in dates])
        require(r is not None, "undefined venue correlation")
        result[symbol] = dict(days=len(dates), correlation=r)
    require(len(common) >= 160, "insufficient adjacent overlap")
    return result


def target(kind, closes, i, offset, held):
    if kind == "SPY":
        return "SPY"
    if kind == "A":
        if offset % 5:
            return held
        scores = {s: v[i-1] / v[i-21] for s, v in closes.items() if s != "SPY"}
    elif held:
        v = closes[held]
        return None if v[i-1] < min(v[i-21:i-1]) else held
    else:
        scores = {s: closes[s][i-1] / max(closes[s][i-56:i-1]) for s in PAIR}
    best = min(scores, key=lambda s: (-scores[s], s))
    return best if scores[best] > 1 else None


def buy(cash, cap, rate, floor, band):
    size = min(cash, cap) / (1 + rate)
    return size if size >= floor and size > band else F(0)


def simulate(panel, start, kind, cap, stress):
    spot = kind == "B"
    entry, exit_cost, floor, band = (15, 25, 150, 50) if spot else (5, 5, 100, 25)
    fee_in, fee_out = F(entry * stress, 10000), F(exit_cost * stress, 10000)
    calendar = [row["ts"] for row in next(iter(panel.values()))]
    first = calendar.index(start)
    dates = calendar[first:]
    require(first >= (56 if spot else 21) and len(dates) > 1 and
            all([r["ts"] for r in rows] == calendar for rows in panel.values()), "unaligned series")
    closes = {s: [F(r["c"]) for r in rows] for s, rows in panel.items()}
    cash = peak = F(cap)
    fees = volume = units = F(0)
    held = None
    trades, switches, exits, signals = [], [], [], []
    drawdown, marks = {}, []
    for j, ts in enumerate(dates):
        i = first + j
        prices = {s: F(rows[i]["o"]) for s, rows in panel.items()}
        old = held
        terminal = ts == dates[-1]
        wanted = None if terminal else target(kind, closes, i, j, held)
        if held and held != wanted:
            proceeds = units * prices[held]
            volume += proceeds
            fees += proceeds * fee_out
            cash += proceeds * (1 - fee_out)
            trades.append(proceeds * (1 - fee_out) / spent - 1)
            exits.append(ts)
            held = None
        if wanted and not held:
            size = buy(cash, cap, fee_in, floor, band)
            if size:
                spent = size * (1 + fee_in)
                cash -= spent
                volume += size
                fees += size * fee_in
                held, units = wanted, size / prices[wanted]
        if old != held:
            switches.append(ts)
        equity = cash + (units * prices[held] if held else 0)
        peak = max(peak, equity)
        drawdown[ts] = 1 - equity / peak
        marks.append(equity)
        if not terminal:
            signals.append((held,))
    # Include the initial fee in interval one, and final liquidation in the last.
    marks[0] = F(cap)
    daily = [float(b / a - 1) for a, b in zip(marks, marks[1:])]
    events = exits if spot else switches
    annual = F(len(events) * 365 * p.DAY, dates[-1] - dates[0])
    rolling = max((sum(t <= u < t + 365*p.DAY for u in events) for t in events), default=0)
    mean = sum(trades, F(0)) * 10000 / len(trades) if trades else None
    failed = []
    if max(annual, rolling) > (30 if spot else 60):
        failed.append("turnover")
    if not trades or cash <= cap or mean <= 0:
        failed.append("no_positive_evidence")
    if spot and stress == 2 and (mean is None or mean < 150):
        failed.append("expectancy_2x")
    stats = dict(net_pct=float(100*(cash/cap-1)), fee_pct=float(100*fees/cap),
                 turnover_x=float(volume/cap), max_dd_pct=float(100*max(drawdown.values())),
                 trips=len(trades), switches=len(switches), annual=float(annual), rolling=rolling,
                 mean_bps=float(mean) if mean is not None else None, failed=failed)
    return stats, drawdown, daily, signals


def sleeve(panel, start, kind, cap):
    runs = [simulate(panel, start, kind, cap, stress) for stress in (1, 2, 3)]
    stats, dd, _, signals = runs[0]
    path = dict(dates=list(dd)[1:], signals=signals, sides=2*stats["trips"],
                days=list(zip(*(r[2] for r in runs), strict=True)))
    return [r[0] for r in runs], dd, path


def campaign():
    funds, a_start, cb, ap, b_start = inputs()
    observed = overlap(cb, ap, b_start)
    result = dict(status="NOT_QUALIFIED", tier3_locked=True, owner_btc_floor="0.000207247",
                  reserve_usd=50, paid_usd=0, adjacent=observed,
                  shadow_only="SOL missing 418 Alpaca days; AVAX LINK LTC excluded")
    for cap in (225, 450):
        a, x, _ = sleeve(funds, a_start, "A", cap)
        b, y, primary = sleeve(cb, b_start, "B", cap)
        check, _, secondary = sleeve(ap, b_start, "B", cap)
        comparison = concordance(primary, secondary)
        dates = sorted(x.keys() & y.keys())
        result[str(cap)] = dict(A=a, B=b, alpaca=check, SPY=sleeve(funds, a_start, "SPY", cap)[0],
                                concordance=comparison, aligned_days=len(dates),
                                dd_corr=corr([float(x[t]) for t in dates], [float(y[t]) for t in dates]))
    return result


if __name__ == "__main__":
    try:
        print(json.dumps(campaign(), sort_keys=True, allow_nan=False))
    except (OSError, ValueError, KeyError, TypeError) as error:
        sys.exit("NOT_SCORED: " + str(error))
