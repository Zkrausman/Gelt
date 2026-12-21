"""Causal offline rotation and two prespecified controls."""
import math
from fractions import Fraction
from statistics import stdev

from research import stats
from research.datalake import lake
from research.stats.pbo import pbo
from research.stats.spa import spa

SYMBOLS = lake.SYMBOLS
CANDIDATES = ("raw", "vol_adjusted", "risk_adjusted")
CONTROLS = ("equal_weight", "ab")
CADENCE = {"weekly": 7, "biweekly": 14, "monthly": 30}
PREFIX = 152
LOOKBACK = 30
FEE = .0025
START = 10000.


def _prices(data):
    if not isinstance(data, dict) or set(data) != set(SYMBOLS):
        raise ValueError("expected all six USD series")
    dates, opens, closes = [], {}, {}
    for symbol in SYMBOLS:
        rows = data[symbol]
        if not isinstance(rows, list) or len(rows) <= PREFIX:
            raise ValueError("need 152 warmup days plus a scored day")
        previous = None
        calendar = []
        opens[symbol], closes[symbol] = [], []
        for row in rows:
            if not isinstance(row, dict) or not isinstance(row.get("t"), str):
                raise ValueError("expected a daily lake row")
            day = lake.parse(row["t"])
            if (lake.stamp(day) != row["t"] or day != lake.boundary(day, lake.STEPS["1Day"])
                    or previous and day - previous != lake.STEPS["1Day"]):
                raise ValueError("expected contiguous UTC midnight Z")
            previous = day
            calendar.append(row["t"])
            if row.get("symbol", symbol) != symbol or row.get("stale", False) is not False:
                raise ValueError("misbound or stale bar")
            o, c = row.get("o"), row.get("c")
            for price in ([c] if o is None else [o, c]):
                if not lake.finite(price) or price <= 0:
                    raise ValueError("expected positive finite prices")
            opens[symbol].append(o)
            closes[symbol].append(c)
        if dates and dates != calendar:
            raise ValueError("misaligned universe")
        dates = calendar
    return dates, opens, closes


def rank(closes, day, method):
    scores = {}
    for symbol in SYMBOLS:
        window = closes[symbol][day-LOOKBACK-1:day]
        momentum = window[-1] / window[0] - 1
        if momentum <= 0:
            continue
        changes = [b/a - 1 for a, b in zip(window, window[1:])]
        if method == "raw":
            score = momentum
        elif method == "vol_adjusted":
            score = momentum / max(.0001, stdev(changes))
        else:
            downside = math.sqrt(math.fsum(min(r, 0)**2 for r in changes) / LOOKBACK)
            score = momentum / max(.0001, downside)
        if not math.isfinite(score):
            raise ValueError("invalid ranking score")
        scores[symbol] = score
    return sorted(scores, key=lambda s: (-scores[s], s))


def select(ranking, held, k, buffer):
    retained = [s for s in ranking[:k+buffer] if s in held]
    return (retained + [s for s in ranking if s not in retained])[:k]


def _ab(closes, day):
    # Mirror the portfolio AB rules and their one-minute publication lag.
    btc, eth = SYMBOLS[:2]
    a = [Fraction(str(x)) for x in closes[btc][day-101:day-1]]
    b = closes[eth][day-152:day-1]
    return [btc if sum(a[-20:])*5 > sum(a) else None,
            eth if b[-1] > max(b[:-1]) else None]


def _slots(held, selected):
    entrants = iter(s for s in selected if s not in held)
    return [s if s in selected else next(entrants, None) for s in held]


def _simulate(prices, method, k, buffer, period, slip):
    dates, opens, closes = prices
    count = {"ab": 2, "equal_weight": len(SYMBOLS)}.get(method, k)
    held = [None] * count
    # Each independent sleeve stores cash when flat and units when long.
    amounts = [START/count] * count
    nav = START
    fees = slippage = gross = 0.
    trades = 0
    daily, decisions = [], []
    for day in range(PREFIX, len(dates)):
        scheduled = (day - PREFIX) % period == 0
        due = (not any(held) if method == "equal_weight" else scheduled)
        if method == "ab" or due:
            if method == "ab":
                target = _ab(closes, day)
            elif method == "equal_weight":
                target = list(SYMBOLS)
            else:
                ranking = rank(closes, day, method)
                target = _slots(held, select(ranking, held, k, buffer))
            changed = [i for i in range(count) if held[i] != target[i]]
            missing = sorted({s for i in changed for s in (held[i], target[i])
                              if s and opens[s][day] is None})
            decision = dict(t=dates[day], target=target, missing_open=missing, fills=[])
            if missing:
                decision["status"] = "MISSING_OPEN"
            else:
                decision["status"] = "INVESTED" if any(target) else "FILTER_CASH"
                for i in changed:
                    old, new = held[i], target[i]
                    if old:
                        price = opens[old][day]
                        proceeds = amounts[i] * price * (1-slip)
                        gross += proceeds
                        fees += proceeds * FEE
                        slippage += amounts[i] * price * slip
                        amounts[i] = proceeds * (1-FEE)
                        decision["fills"].append([old, "sell", price])
                    if new:
                        price = opens[new][day]
                        gross += amounts[i]
                        fees += amounts[i] * FEE
                        amounts[i] = amounts[i] * (1-FEE) / (price * (1+slip))
                        slippage += amounts[i] * price * slip
                        decision["fills"].append([new, "buy", price])
                held = target
            trades += len(decision["fills"])
            decisions.append(decision)
        previous = nav
        nav = math.fsum(q * closes[s][day] if s else q for q, s in zip(amounts, held))
        if not math.isfinite(nav) or nav <= 0 or not all(q > 0 for q in amounts):
            raise ValueError("invalid portfolio value")
        daily.append((nav-previous)/previous)
    return dict(returns=daily, decisions=decisions, net_return=nav/START-1, trades=trades,
                fees_usd=fees, slippage_usd=slippage, gross_traded_usd=gross)


def _compare(books):
    matrix = list(zip(*(books[name]["returns"] for name in CANDIDATES), strict=True))
    counts = [books[name]["trades"] for name in CANDIDATES]
    tests = {}
    for name in CONTROLS:
        benchmark = books[name]["returns"]
        if len(benchmark) != len(matrix):
            raise ValueError("unaligned benchmark")
        tests[name] = (stats.SHORT if min(counts) < 15 else
                       spa(matrix, benchmark, n_trades=counts))
    return dict(pbo=pbo(matrix), family_vs=tests)


def replay(data, *, k=2, buffer=1, cadence="weekly"):
    if (type(k) is not int or not 1 <= k <= len(SYMBOLS)
            or type(buffer) is not int or not 0 <= buffer <= len(SYMBOLS)
            or cadence not in CADENCE):
        raise ValueError("invalid rotation parameters")
    prices = _prices(data)
    report = dict(schema="gelt.rotation.replay.v1", evidence="offline_replay_only",
                  input_sha256=lake.digest(lake.encode(data)), dates=prices[0][PREFIX:],
                  candidates=CANDIDATES, controls=CONTROLS, k=k, buffer=buffer,
                  cadence_days=CADENCE[cadence], lookback=LOOKBACK, fee_bps=25, runs={})
    for multiple in (1, 2, 3):
        books = {name: _simulate(prices, name, k, buffer, CADENCE[cadence], multiple*.0005)
                 for name in CANDIDATES + CONTROLS}
        report["runs"][f"{multiple}x"] = dict(slippage_bps=5*multiple, books=books,
                                              **_compare(books))
    lake.encode(report)
    return report
