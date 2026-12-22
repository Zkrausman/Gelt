"""Local Go/Python wire parity. No fixture downloads or market inputs."""
import json
import os
from pathlib import Path
import socket
import subprocess
import sys
import unittest
from unittest.mock import patch

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import v5_1 as v


def packet(feature, tf):
    rotation = feature == "momentum_rotation"
    return dict(v.FIXED, feature=feature, timeframe=tf, window=5, band_mult_bps=0 if rotation else 12000,
                symbols=list(reversed(v.UNIVERSE)) if rotation else ["BTC/USD"], top_k=2 if rotation else 0,
                target_vol_bps=25, atr_period=27 if tf == "1d" else 4, atr_mult_bps=15000)


def frames(p):
    interval = 3600 if p["timeframe"] == "1h" else 86400
    for i in range(64):
        ts = 1577836800 + interval * i
        rows = []
        for j, symbol in enumerate(sorted(p["symbols"])):
            phase = (i + 3*j) % 16
            c = 1000 + 10*min(phase, 16-phase) - {11: 100, 12: 180}.get(phase, 0)
            if i == 38:
                c = 700

            def price(x):
                return f"{x//10}.{x%10}"

            rows.append(dict(symbol=symbol, ts=ts, known=ts+interval, o=price(c), h=price(c+3),
                             l=price(c-3), c=price(c)))
        yield ts + interval, rows


class V51(unittest.TestCase):
    def setUp(self):
        for name in ("socket", "create_connection", "getaddrinfo"):
            self.enterContext(patch.object(socket, name, side_effect=AssertionError("offline")))

    def test_go_wire_parity(self):
        env = dict(os.environ, GOPROXY="off", GOWORK="off", GOFLAGS="-p=2 -buildvcs=false", GOMAXPROCS="2")
        run = subprocess.run(["go", "test", "-v", "-count=1", "-run", "^TestV51Parity$", "./pkg/rules"],
                             cwd=HERE.parents[1], env=env, check=True, timeout=120, stdout=subprocess.PIPE)
        traces = [line.split(b" ", 2)[1:] for line in run.stdout.splitlines() if line.startswith(b"V51TRACE ")]
        self.assertEqual(len(traces), 6)
        for tf in ("1h", "1d"):
            for feature in ("bollinger_reversion", "keltner_reversion", "momentum_rotation"):
                with self.subTest(tf=tf, feature=feature):
                    p = packet(feature, tf)
                    raw = v.emit(p)
                    go_packet, go_trace = traces.pop(0)
                    self.assertEqual(raw, go_packet)
                    trace = list(v.evaluate(raw, frames(p)))
                    self.assertEqual(json.dumps(trace, separators=(",", ":")).encode(), go_trace)
                    self.assertTrue(any(a["stopped"] for row in trace for a in row))
                    self.assertTrue(all(sum(a["weight_bps"] for a in row) <= 10000 for row in trace))
                    self.assertEqual(trace[:35], list(v.evaluate(raw, list(frames(p))[:35])))

    def test_invalid_packets(self):
        p = packet("momentum_rotation", "1h")
        for change in (dict(window=True), dict(top_k=-1), dict(top_k=0), dict(unknown=1),
                       dict(symbols=["BTC/USD"]*6), dict(target_vol_bps=1.0), dict(sizing="fixed"),
                       dict(atr_mult_bps=float("inf")), dict(timeframe="1m")):
            with self.assertRaises(ValueError):
                v.emit(dict(p, **change))
        for raw in ('{"window":NaN}', '{"a":-Infinity}', '{"top_k":1,' + v.emit(p).decode()[1:],
                    v.emit(p).decode().replace('"band_mult_bps":0', '"band_mult_bps":-0')):
            with self.assertRaises(ValueError):
                v.compile_v51(raw)

    def test_closed_only(self):
        p = packet("keltner_reversion", "1d")
        at, rows = next(frames(p))
        for change in (dict(known=at+1), dict(known=at-1), dict(l="0"), dict(c="NaN"),
                       dict(c="Inf"), dict(c="1e1"), dict(c=100.0), dict(extra="1")):
            with self.assertRaises(ValueError):
                list(v.evaluate(v.emit(p), [(at, [dict(rows[0], **change)])]))
        with self.assertRaises(ValueError):
            list(v.evaluate(v.emit(p), [(at, rows)]*2))
