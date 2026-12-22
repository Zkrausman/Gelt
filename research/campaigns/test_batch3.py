"""In-memory fixtures only. Never open or score any historical holdout."""
import json
import math
from pathlib import Path
import unittest
from unittest.mock import patch

from research.campaigns import batch3_cross_asset as b
from research.datalake import lake


def fixture():
    origin = lake.parse("2020-01-01T00:00:00Z")
    dates = [lake.stamp(origin+i*b.DAY) for i in range(800)]
    panel = {}
    for j, symbol in enumerate(lake.SYMBOLS):
        rows = []
        prior = 100
        for i, t in enumerate(dates):
            price = round(100+10*math.sin(i*.09+j)+i*.03+3*math.cos(i*.31), 2)
            rows.append(dict(t=t, o=prior, h=max(prior, price)+1,
                             l=min(prior, price)-1, c=price, v=1))
            prior = price
        panel[symbol] = rows
    return panel


class Batch3(unittest.TestCase):
    def test_frozen_matrix_and_missing(self):
        self.assertEqual(b.N, 60)
        self.assertEqual(set(b.TRIALS.values()),
                         {(s, k) for s in lake.SYMBOLS for k in b.PLAN["signals"]})
        self.assertEqual(len(b.PLAN["signals"]["blend8"]), 8)
        with patch.object(lake, "catalog", return_value={}), patch.object(b, "evaluate") as score:
            report = b.campaign(Path("."), None, False)
            score.assert_not_called()
        self.assertEqual(len(report["rows"]), 60)
        self.assertEqual(report["go_allowlist_expansion_request"], [])
        self.assertTrue(all(r["holdout"] is None and r["selected"] is None for r in report["rows"]))
        self.assertIn("## Go Allowlist Expansion Request", b.markdown(report))
        self.assertEqual(report, json.loads(lake.encode(report)))

    def test_pins_and_coverage(self):
        panel = fixture()
        s = b.COINS[0]
        rows = panel[s]
        now = lake.parse("2025-01-01T00:00:00Z")
        entry = dict(symbol=s, feed="us", timeframe="1Day", source=lake.alpaca.SOURCE,
                     count=len(rows), start=rows[0]["t"], minimum=rows[0]["t"],
                     maximum=rows[-1]["t"], fetched_at=lake.stamp(lake.parse(rows[-1]["t"])+1.5*b.DAY),
                     end=lake.stamp(lake.parse(rows[-1]["t"])+b.DAY), sha256=lake.digest(lake.encode(rows)))
        entries = {s+":1Day": entry}
        payload = dict(schema_version=1, series=entries, extra="metadata")
        def check(pin, data):
            manifest = lake.encode(dict(manifest=payload, sha256=lake.digest(lake.encode(payload))))
            with patch.object(Path, "exists", return_value=True), patch.object(
                    Path, "read_bytes", autospec=True,
                    side_effect=lambda p: manifest if p.name == "manifest.json" else data):
                return b.history(Path("."), pin, now)[0][s]["status"]
        pin = lake.digest(lake.encode(payload))
        self.assertEqual(check("0"*64, lake.encode(rows)), "UNPINNED")
        self.assertEqual(check(pin, lake.encode(rows)), "PASS")
        self.assertEqual(check(pin, b"[]"), "INVALID")
        entry["count"] = 800.0
        self.assertEqual(check(lake.digest(lake.encode(payload)), lake.encode(rows)), "INVALID")
        entry["count"] = 800
        rows[0]["provenance"] = "synthetic_stress"
        entry["sha256"] = lake.digest(lake.encode(rows))
        self.assertEqual(check(lake.digest(lake.encode(payload)), lake.encode(rows)), "INVALID")

    def test_stale_verified_snapshot_blocks_scoring(self):
        entries, objects = {}, {}
        for s, rows in fixture().items():
            data = lake.encode(rows)
            sha = lake.digest(data)
            objects[sha] = data
            end = lake.parse(rows[-1]["t"])+b.DAY
            entries[s+":1Day"] = dict(symbol=s, feed="us", timeframe="1Day",
                source=lake.alpaca.SOURCE, count=len(rows), sha256=sha,
                start=rows[0]["t"], minimum=rows[0]["t"], maximum=rows[-1]["t"],
                end=lake.stamp(end), fetched_at=lake.stamp(end+b.DAY))
        payload = dict(schema_version=1, series=entries)
        pin = lake.digest(lake.encode(payload))
        manifest = lake.encode(dict(manifest=payload, sha256=pin))
        with patch.object(Path, "exists", return_value=True), patch.object(
                Path, "read_bytes", autospec=True,
                side_effect=lambda p: manifest if p.name == "manifest.json" else objects[p.stem]), \
                patch.object(b, "evaluate", side_effect=AssertionError("stale panel scored")) as score:
            report = b.campaign(Path("."), pin, True)
            score.assert_not_called()
        self.assertEqual(report["status"], "UNSCORED")
        self.assertEqual([v["status"] for v in report["coverage"].values()], ["STALE"]*6)
        self.assertEqual(report["go_allowlist_expansion_request"], [])

    def test_holdout_isolation_and_complete_evaluation(self):
        panel, split, dates, a, cutoff = b.overlap(fixture())
        self.assertEqual((a, cutoff), (480, 640))
        self.assertEqual(split["untouched_holdout"][0], dates[640])
        rates = [b.F(0)] * 320
        scored = b.evaluate(panel, a, cutoff, rates)
        self.assertEqual(len(scored["correlation"]), 61)
        self.assertTrue(all(len(row) == 61 for row in scored["correlation"].values()))
        self.assertEqual(len(scored["rows"]), 60)
        for rows in panel.values():
            for row in rows[cutoff:]:
                row.update(o=13, h=14, l=11, c=12)
        pre = b.validation(panel, a, cutoff, rates[:160])
        for row in scored["rows"]:
            self.assertEqual(set(row["net_by_bp"]), {"5", "10", "15"})
            self.assertEqual(pre[row["trial"]], {k: row[k] for k in pre[row["trial"]]})
        lake.encode(scored)

    def test_rv_and_cash(self):
        bars = [{"Close": b.F(100+i)} for i in range(25)]
        before = b.rv_scale(bars, 23)
        self.assertGreater(before, 0)
        self.assertLessEqual(before, 1)
        bars[22]["Close"] = b.F(1)
        self.assertEqual(before, b.rv_scale(bars, 23))
        self.assertLess(b.rv_scale(bars, 24), 1)
        rates = b.dated_rates(b"date,yield\n2024-01-01,0.0365\n", ["2024-01-02T00:00:00Z"])
        self.assertEqual(rates, [b.F(1, 10000)])
        with self.assertRaises(ValueError):
            b.dated_rates(b"date,yield\n2024-01-01,0.0365,extra\n", ["2024-01-02T00:00:00Z"])
        with self.assertRaises(KeyError):
            b.dated_rates(b"date,yield\n2024-01-02,0.0365\n", ["2024-01-02T00:00:00Z"])

    def test_gates(self):
        row = dict(selected=True, trades=15, net_by_bp={"5": .05, "10": .04, "15": .03},
                   dsr=.95, bonferroni_p=.05, corr_ab=-.49, delta_sharpe=.01, delta_dd=0)
        self.assertTrue(b.qualifies(row))
        for k, bad in dict(selected=False, trades=14, dsr=.94, bonferroni_p=None,
                           corr_ab=-.5, delta_sharpe=0, delta_dd=.01).items():
            self.assertFalse(b.qualifies(dict(row, **{k: bad})))
