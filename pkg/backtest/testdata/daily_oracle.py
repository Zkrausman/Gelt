"""Exercise the unchanged #337 targets and trade functions as an offline oracle."""
import json
import os
import sys
from datetime import date
from fractions import Fraction as F
from pathlib import Path

sys.path.insert(0, str(Path("benchmark519").resolve()))
import benchmark as b

cache = os.environ.get("GELT_519_CACHE")
if cache:
    prices = b.load(Path(cache), [])["BTC/USD"]
else:
    # Start already above, then exit, tie and re-enter before liquidation.
    prices = {}
    for i in range(300):
        price = str(100 + (i >= 130) * 10 - (i >= 160) * 20 + (i >= 280) * 30)
        prices[b.FIRST + i*b.DAY] = dict(o="101.99", c=price, h="130", l="80")

for year in (range(2022, 2027) if cache else [2021]):
    start = date(year, 1, 1) if cache else b.FIRST + 152*b.DAY
    end = min(b.LAST, date(year, 12, 31)) if cache else max(prices)
    days = [start + i*b.DAY for i in range(-152, (end-start).days+1)]
    bars = [dict(Day=b.stamp(d), Open=prices[d]["o"], Close=prices[d]["c"]) for d in days]
    data = [{k: F(prices[d][k]) for k in "ohlc"} for d in days]
    for bp in (5, 10):
        cash, btc, slip = F(10000), F(0), F(bp, 10000)
        path = []
        for i in range(152, len(days)):
            weight = b.targets(data[i-152:i-1], False)[1][b.RULES.index("sma")]
            cash, btc, _ = b.trade(cash, btc, data[i]["o"], weight, slip)
            step = dict(Day=b.stamp(days[i]), OpenCash=str(cash), OpenBTC=str(btc),
                        Decision=dict(Ready=True, Long=bool(weight), Enter=bool(weight), Exit=not weight))
            if i == len(days)-1:
                cash, btc, _ = b.trade(cash, btc, data[i]["c"], F(0), slip)
            path.append(dict(step, Cash=str(cash), BTC=str(btc)))
        print(json.dumps(dict(Bars=bars, Slip=bp, Path=path)))
