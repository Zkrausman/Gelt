"""Invented bars only. No network or provider credentials."""
import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import benchmark as b
import fetch
from benchmark import DAY, F


def flat(day):
    return dict(t=b.stamp(day), o="100", h="100", l="100", c="100", v="1")


class Research(unittest.TestCase):
    def test_curve_includes_initial_peak_trough_and_recovery(self):
        path = [("bull", F(1, 3), 0), ("bear", F(-1, 4), 0), ("chop", F(1, 2), 0)]
        wealth, stats = b.summarize(path, b.FIRST)
        curve = stats["curve"]
        self.assertEqual([p["at"] for p in curve], [b.stamp(b.FIRST+i*DAY) for i in range(4)])
        self.assertEqual([p["equity"] for p in curve], ["10000", "40000/3", "10000", "15000"])
        self.assertEqual([p["drawdown"] for p in curve], ["0", "0", "-1/4", "0"])
        self.assertEqual(F(curve[-1]["equity"]), 10000*wealth)
        self.assertEqual(F(stats["max_drawdown"]), F(1, 4))

    def test_viewer_bounds_keep_lossless_companion(self):
        wide = str(F(10**550, 10**550+1))
        point = dict(at=b.stamp(b.FIRST), equity=wide, drawdown="0")
        board = [dict(status="NOT_PROVED"), dict(status="SCORED", curve=[point])]
        with tempfile.TemporaryDirectory() as tmp:
            out = Path(tmp)
            b.export(out, board, [])
            data = json.loads((out/"leaderboard.json").read_bytes())
            source = (out/"curves-exact.json").read_bytes()
            self.assertEqual(data["exact_curves_sha256"], b.digest(source))
            self.assertEqual(json.loads(source), [dict(row_index=1, curve=[point])])
            self.assertEqual(point["equity"], wide)
            self.assertNotIn("curve", data["rows"][0])
            self.assertEqual(data["rows"][1]["curve"][0]["equity"], "1.000000000000")
            with self.assertRaisesRegex(ValueError, "curve limit"):
                b.export(out, [dict(curve=[point]*65537)], [])

    def test_invalid_timestamp_preserves_other_dates(self):
        gaps = []
        with patch.object(b, "LAST", b.FIRST+2*DAY):
            rows = [flat(b.FIRST), {"t": "bad-date"}, flat(b.LAST)]
            self.assertEqual(list(b.validate(rows, "BTC/USD", gaps)), [b.FIRST, b.LAST])
            self.assertEqual(gaps, ["BTC/USD invalid timestamp at row 1",
                                    "BTC/USD unavailable 2021-01-02"])

    def test_slow_success_is_rejected(self):
        with patch.object(fetch, "HTTPSConnection") as connection, patch(
                "time.monotonic", side_effect=[0, 0, 70]), patch("signal.setitimer") as timer:
            response = connection.return_value.getresponse.return_value
            response.status = 200
            response.read.return_value = b"late"
            with self.assertRaisesRegex(RuntimeError, "deadline"):
                fetch.get(fetch.QUERY)
            self.assertEqual([c.args[1] for c in timer.call_args_list], [15, 0])
            connection.return_value.close.assert_called_once()

    def test_exact_round_trip_and_minimum(self):
        slip = F(5, 10000)
        cash, units, turns = b.trade(F(10000), F(0), F(100), F(1), slip)
        self.assertEqual((cash, units, turns), (0, F("99.700149925"), 1))
        self.assertEqual(b.trade(cash, units, F(100), F(0), slip),
                         (F("9940.117410"), 0, 1-slip))
        self.assertEqual(b.trade(F(9), F(0), F(1), F(1), slip), (9, 0, 0))
        self.assertEqual(b.trade(F(0), F(1), F(10), F(0), slip), (0, 1, 0))

    def test_lag_reset_and_missing(self):
        start = b.FIRST + 365*DAY
        bars = {start+i*DAY: flat(start+i*DAY) for i in range(-152, 4)}
        bars[start-DAY].update(c="130", h="130")
        paths = b.fold(bars, start, start+3*DAY, F(0))
        for j in (1, 2, 3, 4, 5, 6):
            self.assertEqual(paths[j][0], ("chop", 0, 0))
            self.assertEqual(paths[j][1][0], "bull")
            self.assertLess(paths[j][1][1], 0)
        self.assertEqual([x[2] for x in paths[0]], [1, 0, 0, 1])
        self.assertEqual(paths[5][-1][2], 1)
        self.assertEqual(b.fold(bars, start+2*DAY, start+3*DAY, F(0))[5][0][2], 0)
        del bars[start-DAY]
        self.assertIsNone(b.fold(bars, start, start+DAY, F(0)))

    def test_undefined_and_thresholds(self):
        history = [dict(c=F(100), h=F(100), l=F(100)) for _ in range(151)]
        history[-1] = dict(c=F(120), h=F(120), l=F(120))
        self.assertEqual(b.targets(history, False)[1][2], 0)
        history[-1] = history[0]
        self.assertEqual(b.targets(history, False)[1], (1, 0, 0, 0, 0, 0, 0))
        _, stats = b.summarize([("bear", F(0), F(0))]*3, b.FIRST)
        self.assertIsNone(stats["sharpe"])
        self.assertIsNone(stats["regimes"][0]["net_return"])
        self.assertEqual(stats["regimes"][1]["sample_count"], 3)

    def test_invalid_gaps_and_pins(self):
        bad = flat(b.FIRST)
        bad["l"] = "101"
        gaps = []
        with patch.object(b, "LAST", b.FIRST+2*DAY):
            self.assertEqual(list(b.validate([bad, flat(b.LAST)], "BTC/USD", gaps)), [b.LAST])
            self.assertEqual(len(gaps), 3)
            with self.assertRaises(ValueError):
                b.validate([bad, bad], "BTC/USD", [])
        with tempfile.TemporaryDirectory() as tmp:
            (Path(tmp)/"0.json").write_bytes(b"changed")
            with self.assertRaisesRegex(ValueError, "SHA-256"):
                b.load(Path(tmp), [])

    def test_contract_and_replay(self):
        bars = {b.FIRST+i*DAY: flat(b.FIRST+i*DAY) for i in range(368)}
        with patch.object(b, "LAST", b.FIRST+367*DAY):
            def run():
                return list(b.rows("BTC/USD", bars, "taker25-slip5", F(5, 10000)))
            results = run()
            self.assertEqual(b.encode(results), b.encode(run()))
            self.assertEqual(results[0]["outcome"], "tie")
            self.assertEqual(results[1]["outcome"], "beat")
            for row in results[7:10]:
                self.assertEqual(row["status"], "NOT_PROVED")
                self.assertNotIn("curve", row)
                self.assertTrue(all(row[key] is None for key in b.METRICS))
            del bars[b.LAST]
            self.assertTrue(all(row["status"] == "NOT_PROVED" for row in run()))

    def test_pagination_and_rate_limit(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(fetch, "get") as get:
            get.side_effect = [b'{"next_page_token":"a"}', b'{"next_page_token":null}']
            root = Path(tmp)/"cache"
            with patch.dict(fetch.QUERY, end="2020-01-01T23:59:59Z"):
                fetch.fetch(root)
            self.assertEqual(get.call_args.args[0]["page_token"], "a")
            self.assertEqual(len(json.loads((root/"receipt.json").read_bytes())["pages"]), 2)
        with patch.object(fetch, "HTTPSConnection") as connection, patch("time.sleep") as sleep:
            response = connection.return_value.getresponse.return_value
            response.status = 429
            response.read.return_value = b'{"code":429}'
            response.getheader.return_value = "4"
            with self.assertRaisesRegex(RuntimeError, "exhausted"):
                fetch.get(fetch.QUERY)
            self.assertEqual(connection.call_count, 4)
            self.assertEqual(sleep.call_count, 3)
            self.assertEqual(sleep.call_args_list[0].args[0], 4)
