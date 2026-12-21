"""Independent exact signal oracle and #519 cost accounting."""
import json
import subprocess
from fractions import Fraction as F
from math import prod

from paper_daily import b


def bridge(binary, **request):
    return json.loads(subprocess.run([binary], input=json.dumps(request).encode(),
                                     stdout=subprocess.PIPE, timeout=60, check=True).stdout)


def votes(signal, closes, highs, lows):
    kind, n, m = (signal[k] for k in ("kind", "n", "m"))
    long = False
    prev = None
    gain = loss = F(0)
    ema = {}
    for i, c in enumerate(closes):
        if kind == "rsi14":
            if i:
                change = c - closes[i-1]
                gain = gain * (F(13, 14) if i > 14 else 1) + max(change, F(0))/14
                loss = loss * (F(13, 14) if i > 14 else 1) + max(-change, F(0))/14
            if i >= 14:
                rsi = 100*gain/(gain+loss) if gain+loss else 50
                long = rsi < n or (long and rsi < m)
        elif kind in ("sma", "sma_cross", "ema_cross"):
            for k in (n, m):
                if i+1 >= k:
                    if kind == "ema_cross" and k in ema:
                        ema[k] += (c-ema[k])*2/(k+1)
                    else:
                        ema[k] = sum(closes[i+1-k:i+1])/k
            if m in ema:
                spread = ema[n]-ema[m]
                if kind == "sma":
                    long = spread > 0
                elif prev is not None:
                    long = prev <= 0 < spread or (long and not prev >= 0 > spread)
                prev = spread
        elif kind == "log_ma_spread" and i+1 >= n:
            long = c**n > prod(closes[i+1-n:i+1])
        elif i >= n:
            if kind == "channel":
                long = c > max(highs[i-n:i]) or (long and c >= min(lows[i-m:i]))
            elif kind == "momentum":
                long = c > closes[i-n]
            elif kind == "breakout":
                long = c > max(closes[i-n:i])
        if (yield long):
            long = False


def oracle(packet, bars, start, bp, rates):
    closes, highs, lows = ([F(bar[k]) for bar in bars] for k in ("Close", "High", "Low"))
    streams = [votes(s, closes, highs, lows) for s in packet["signals"]]
    stopped = None
    stop = None
    for i in range(2, len(bars)):
        weight = F(sum(g.send(stopped) for g in streams), len(streams))
        stopped = False
        if i < start:
            continue
        if not weight:
            stop = None
        elif packet["stop_bp"]:
            if stop is None:
                stop = F(bars[i]["Open"])*(1+F(bp, 10000))*(1-F(packet["stop_bp"], 10000))
            if lows[i] <= stop:
                stopped, stop = True, None
        rate = F(rates[i-start]["Return"]) if not weight and rates else F(0)
        yield weight, rate, lows[i] if stopped else None


def decisions(binary, packet, bars, start, bp, rates=()):
    steps = bridge(binary, Packet=packet, Bars=bars, Start=start, Slip=bp, Rates=rates)
    expected = oracle(packet, bars, start, bp, rates)
    for i, (step, check) in enumerate(zip(steps, expected, strict=True), start):
        actual = F(step["Weight"]), F(step["Carry"]), F(step["StopFill"]) if step["StopFill"] else None
        if actual != check:
            raise ValueError(f"v4 parity failure {bars[i]['Day']} {actual} != {check}")
        yield actual


def path(bars, steps, bp):
    cash, units, prior = F(10000), F(0), F(10000)
    slip = F(bp, 10000)
    for i, (bar, (weight, rate, stop)) in enumerate(zip(bars, steps, strict=True)):
        cash, units, turn = b.trade(cash, units, F(bar["Open"]), weight, slip)
        if bool(units) != bool(weight):
            raise ValueError("unfilled transition")
        cash *= 1+rate
        close = F(bar["Close"])
        if stop or i == len(bars)-1:
            cash, units, sale = b.trade(cash, units, stop or close, F(0), slip)
            if units:
                raise ValueError("unfilled liquidation")
            turn += sale
        equity = cash + units*close
        yield equity/prior-1, turn
        prior = equity
