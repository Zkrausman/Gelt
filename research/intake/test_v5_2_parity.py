"""Frozen invented v5.2 mechanics. No historical candles or network inputs."""
from hashlib import sha256
import json
import os
from pathlib import Path
import socket
import subprocess
import unittest
from unittest.mock import patch

if __package__:
    from . import v5_2 as v
else:
    import v5_2 as v

ROOT = Path(__file__).resolve().parents[2]


def vectors():
    return json.loads((ROOT / "testdata/wire_contracts.json").read_bytes())["v5_2"]


def frames(p):
    step = 3600 if p["timeframe"] == "1h" else 86400
    for i in range(64):
        ts = 1577836800 + step*i
        rows = []
        for s in sorted(p["symbols"]):
            j = v.UNIVERSE.index(s)
            price = 1000 + (j+1)*i + (i*7+j*3) % 11
            if i in (30, 46):
                price += 40 + j*12
            if i in (31, 47):
                price -= 150 + j*22
            if i in (37, 53):
                price -= 90 if j % 2 else 0
            rows.append(dict(symbol=s, ts=ts, known=ts+step, o=str(price),
                             h=str(price+2), l=str(price-2), c=str(price)))
        yield ts+step, rows


def compact(value):
    return json.dumps(value, sort_keys=True, separators=(",", ":")).encode()


class V52Parity(unittest.TestCase):
    def setUp(self):
        for name in ("socket", "create_connection", "getaddrinfo"):
            self.enterContext(patch.object(socket, name, side_effect=AssertionError("offline")))

    def test_wire(self):
        env = dict(os.environ, GOPROXY="off", GOWORK="off", GOFLAGS="-p=2 -buildvcs=false", GOMAXPROCS="2")
        process = subprocess.run(["go", "test", "-v", "-count=1", "-run", "^TestV52Parity$", "./pkg/rules"],
                                 cwd=ROOT, env=env, stdout=subprocess.PIPE, timeout=120, check=True)
        go = [line.split(b" ", 2)[1:] for line in process.stdout.splitlines() if line.startswith(b"V52TRACE ")]
        self.assertEqual(len(go), 12)
        coverage = {}
        for case, (go_packet, go_trace) in zip(vectors(), go, strict=True):
            p = case["packet"]
            with self.subTest(packet=p):
                coverage.setdefault((p["feature"], p["timeframe"]), set()).update(p["symbols"])
                raw = v.emit(p)
                self.assertEqual(raw, compact(p))
                self.assertEqual(go_packet, raw)
                result = list(v.evaluate(raw, frames(p)))
                self.assertEqual(go_trace, compact(result))
                self.assertEqual(sha256(go_trace).hexdigest(), case["trace_sha256"])
                self.assertEqual(result[case["index"]], case["allocation"])
                self.assertEqual(result[:38], list(v.evaluate(raw, list(frames(p))[:38])))
                self.assertTrue(any(x["stopped"] for row in result for x in row))
                for i, row in enumerate(result):
                    self.assertEqual([x["symbol"] for x in row], sorted(p["symbols"]))
                    self.assertLessEqual(sum(x["weight_bps"] for x in row), 10000)
                    if p["feature"] == v.PAIRS:
                        self.assertLessEqual(sum(x["weight_bps"] > 0 for x in row), 1)
                    for x in row:
                        self.assertIs(type(x["weight_bps"]), int)
                        self.assertGreaterEqual(x["weight_bps"], 0)
                        if x["stopped"] or i < max(20, p["window"], p["atr_period"]-1):
                            self.assertEqual(x["weight_bps"], 0)
        for tf in ("1h", "1d"):
            for feature in (v.REGIME, v.CHANNEL, v.PAIRS):
                self.assertEqual(coverage[feature, tf], set(v.UNIVERSE))

    def test_schema(self):
        for row in vectors():
            p = row["packet"]
            for change in (dict(timeframe="1m"), dict(symbols=["DOGE/USD"]), dict(symbols=["BTC/USD"]*2),
                           dict(symbols=[]), dict(window=True), dict(window=366), dict(atr_period=1),
                           dict(atr_mult_bps=0), dict(extra=0), dict(position="SHORT"), dict(top_k=7)):
                with self.assertRaises(ValueError):
                    v.emit(dict(p, **change))
            reverse = v.emit(dict(p, symbols=p["symbols"][::-1]))
            if p["feature"] == v.PAIRS:
                self.assertNotEqual(reverse, v.emit(p))
                for n in (1, 3):
                    with self.assertRaises(ValueError):
                        v.emit(dict(p, symbols=list(v.UNIVERSE[:n])))
            else:
                self.assertEqual(reverse, v.emit(p))
            raw = v.emit(p)
            for bad in (b'{"window":2,'+raw[1:], raw.replace(b'"window":', b'"Window":'),
                        raw.replace(b'"window":5', b'"window":5.0'), raw+b'{}'):
                with self.assertRaises(ValueError):
                    v.compile_v52(bad)

    def test_frame(self):
        p = vectors()[0]["packet"]
        raw = v.emit(p)
        rows = list(frames(p))
        at, frame = rows[0]
        for change in (dict(known=at+1), dict(known=at-1), dict(ts=at), dict(l="0"), dict(c="1e3"),
                       dict(symbol=frame[1]["symbol"]), dict(h="1")):
            with self.assertRaises(ValueError):
                list(v.evaluate(raw, [(at, [dict(frame[0], **change), *frame[1:]])]))
        for invalid in ([rows[0], rows[2]], [rows[0]]*2, [(at, frame[:-1])]):
            with self.assertRaises(ValueError):
                list(v.evaluate(raw, invalid))
