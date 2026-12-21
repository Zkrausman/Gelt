"""Read the externally SHA-256-verified private #519 JSON pair."""

import json

from .bootstrap import bootstrap
from .pbo import pbo
from .spa import spa

RULES = ("hold", "brk150", "momentum7", "roc9", "sma", "donchian", "voltrend")
PIN = "d5c9b2d22d93f73dbbbb6e54e183383bba4834743c6b2b1ad492e44b205f8f53"


def dates():
    for year in range(2022, 2027):
        for month, days in enumerate((31, 29 if year == 2024 else 28, 31, 30, 31, 30,
                                      31, 31, 30, 31, 30, 31), 1):
            for day in range(1, days + 1):
                yield f"{year}-{month:02}-{day:02}T00:00:00Z"
                if (year, month, day) == (2026, 12, 21):
                    return


def returns(curve, calendar):
    if [p["at"] for p in curve] != calendar or curve[0]["equity"] != "10000":
        raise ValueError("missing or misaligned daily marks")
    result = []
    a, b = 10000, 1
    for mark in curve[1:]:
        top, _, bottom = mark["equity"].partition("/")
        c, d = int(top), int(bottom or "1")
        if min(c, d) <= 0:
            raise ValueError("invalid equity")
        # Subtract before conversion to avoid cancellation on nearly flat days.
        result.append((c*b - a*d) / (a*d))
        a, b = c, d
    return result


def baseline(board, companion):
    if board["exact_curves_sha256"] != PIN:
        raise ValueError("unexpected companion pin")
    curves = {item["row_index"]: item["curve"] for item in companion}
    if len(curves) != len(companion):
        raise ValueError("duplicate row index")
    calendar = list(dates())
    report = {}
    for symbol in ("BTC/USD", "ETH/USD"):
        data = {}
        counts = {}
        for i, row in enumerate(board["rows"]):
            if (row["symbol"] != symbol or row["fee_tier"] != "taker25-slip5"
                    or row["status"] != "SCORED" or row["oos_start"] != calendar[0]
                    or row["oos_end"] != calendar[-1]):
                continue
            name = row["strategy_id"].removeprefix("daily.")
            if name in data or row["strategy_id"] != "daily." + name:
                raise ValueError("invalid strategy")
            data[name] = returns(curves[i], calendar)
            # #519 trade() exchanges at most 1 NAV per execution. Truncate
            # the published turnover to certify a conservative lower bound.
            turns = row.get("turnover") or "0"
            counts[name] = int(turns.partition(".")[0])
        if set(data) != set(RULES):
            raise ValueError("incomplete family")
        matrix = list(zip(*(data[name] for name in RULES[1:])))
        minimum = min(counts[k] for k in RULES[1:])
        report[symbol] = dict(pbo=pbo(matrix),
                              family=spa(matrix, data["hold"], n_trades=minimum),
                              sma=spa(list(zip(data["sma"])), data["hold"], n_trades=counts["sma"]),
                              intervals={k: bootstrap(data[k]) for k in RULES})
    return report


if __name__ == "__main__":
    with open("leaderboard.json") as leaderboard, open("curves-exact.json") as exact:
        print(json.dumps(baseline(json.load(leaderboard), json.load(exact)),
                         sort_keys=True, allow_nan=False))
