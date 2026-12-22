import io
import json
import subprocess
import sys
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout
from datetime import timedelta
from pathlib import Path
from unittest.mock import patch

from research.datalake import __main__ as cli, alpaca, lake

TAPE = Path(__file__).parent / "fixtures" / "btc.tape"
START = lake.parse("2020-01-01T00:00:00Z")
DAY = timedelta(days=1)
SYNC = ["sync", "--symbol", "BTC/USD", "--timeframe", "1Day", "--start", lake.stamp(START)]


class LakeTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.rows = json.loads(TAPE.read_bytes())["bars"]["BTC/USD"]

    def command(self, action, expected="PASS"):
        result = subprocess.run([sys.executable, "-m", "research.datalake", action,
                                 "--dir", str(self.root)], capture_output=True, text=True)
        self.assertEqual(result.returncode, int(expected != "PASS"), result)
        self.assertEqual(json.loads(result.stdout)["status"], expected)
        return result.stdout

    def ingest(self, days, rows, expected="PASS"):
        out = io.StringIO()
        with patch.object(cli, "datetime") as clock, patch.object(alpaca, "request") as req, \
                patch.object(alpaca.time, "sleep"), redirect_stdout(out), \
                patch.object(sys, "argv", ["lake", *SYNC, "--dir", str(self.root)]):
            clock.now.return_value = START + days * DAY + timedelta(hours=9)
            req.return_value = 200, None, json.dumps({"bars": {"BTC/USD": rows},
                                                     "next_page_token": None}).encode()
            self.assertEqual(cli.main(), int(expected != "PASS"), out.getvalue())
            self.report = json.loads(out.getvalue())
            self.assertEqual(self.report["status"], expected)
            return req

    def test_incremental_and_offline_export(self):
        self.ingest(5, self.rows)
        self.assertFalse(self.ingest(5, []).called)
        req = self.ingest(6, self.rows[-1:])
        self.assertEqual(req.call_args.args[0]["start"], self.rows[-1]["t"])
        for action in ("audit", "status", "export-manifest"):
            self.assertEqual(self.command(action), self.command(action))
        result = json.loads(self.command("export-manifest"))
        entry = result["series"]["BTC/USD:1Day"]
        self.assertEqual(lake.read(self.root, entry), self.rows)
        self.assertEqual(result["split"]["untouched_holdout"],
                         ["2020-01-05T00:00:00Z", "2020-01-07T00:00:00Z"])
        (self.root / "objects" / (entry["sha256"] + ".json")).write_bytes(b"[]")
        for action in ("audit", "status", "export-manifest"):
            self.command(action, "CHECKSUM")
        self.assertFalse(self.ingest(7, [], "REFUSED").called)

    def test_six_coin_manifest_pin_and_overlap(self):
        entries = {}
        end = START + 6 * DAY
        for symbol in lake.SYMBOLS:
            for frame, step in lake.STEPS.items():
                rows = [dict(self.rows[0], t=lake.stamp(START + i * step))
                        for i in range((end - START) // step)]
                with patch.object(alpaca, "bars", return_value=rows):
                    lake.sync(self.root, entries, symbol, frame, START, end)
        lake.publish(self.root, entries)
        self.assertEqual(len(entries), 12)
        exported = json.loads(self.command("export-manifest"))
        self.assertEqual(exported["series"], entries)
        self.assertEqual(exported["split"]["train"][0], lake.stamp(START))
        self.assertEqual(exported["split"]["untouched_holdout"][1], lake.stamp(end))
        envelope = json.loads((self.root / "manifest.json").read_bytes())
        payload = {k: exported[k] for k in ("schema_version", "series")}
        self.assertEqual(lake.digest(lake.encode(payload)), envelope["sha256"])
        payload["series"]["LINK/USD:1Hour"]["count"] -= 1
        self.assertNotEqual(lake.digest(lake.encode(payload)), envelope["sha256"])

    def test_gaps_and_failed_refresh(self):
        self.ingest(6, self.rows[1:3] + self.rows[4:5], "GAP")
        report = json.loads(self.command("audit", "GAP"))
        self.assertEqual(len(report["series"]["BTC/USD:1Day"]["gaps"]), 3)
        self.command("export-manifest", "GAP")
        before = self.command("status", "GAP")
        self.ingest(6, [dict(self.rows[-1], h=1)], "INVALID")
        self.assertEqual(self.report["series"]["BTC/USD:1Day"]["errors"], ["invalid_ohlc"])
        self.assertEqual(self.command("status", "GAP"), before)

    def test_duplicate_report_before_publication(self):
        self.ingest(6, [self.rows[0]] * 2, "INVALID")
        self.assertFalse(self.report["published"])
        self.assertEqual(self.report["series"]["BTC/USD:1Day"]["errors"], ["duplicate"])
        self.command("audit", "EMPTY")

    def test_quality(self):
        a, b, c = self.rows[:3]
        result = lake.inspect([dict(b, h=1), a, a, dict(c, l=0)], "1Day",
                              START, START + 3 * DAY, START + 2 * DAY)
        self.assertEqual(result["errors"], ["duplicate", "incomplete", "invalid_ohlc",
                                            "invalid_price", "non_monotonic"])
        for price in (-1, float("nan"), True):
            self.assertIn("invalid_price", lake.inspect([dict(a, c=price)], "1Day",
                          START, START + DAY, START + DAY)["errors"])

    def test_hour_close(self):
        entries = {}
        first = self.rows[0]
        with patch.object(alpaca, "bars", return_value=[
                first, dict(first, t="2020-01-01T01:00:00Z")]):
            lake.sync(self.root, entries, "SOL/USD", "1Hour", START,
                      START + timedelta(minutes=119))
        self.assertEqual(entries["SOL/USD:1Hour"]["count"], 1)

    def test_rates(self):
        csv = self.root / "rates.csv"
        csv.write_text("date,yield\n2020-01-01,-0.001\n")
        path = self.root / "rates.json"
        path.write_text('[{"date":"2020-01-01","yield":-0.001}]')
        self.assertEqual(lake.yields(path), lake.yields(csv))
        subprocess.run([sys.executable, "-m", "research.datalake", "sync", "--dir",
                        str(self.root), "--rates", str(path), "--source", "fixture"],
                       check=True, capture_output=True)
        self.assertEqual(json.loads(self.command("status"))["series"]["rates"]["source"],
                         "fixture")

    @patch.object(alpaca.time, "sleep")
    @patch.object(alpaca, "request")
    def test_retries_and_paging(self, request, sleep):
        log = io.StringIO()
        request.side_effect = [(429, "5", b'{"code":42,"message":"private"}'),
                               TimeoutError(), (503, "4", b""),
                               (200, None, b'{"bars":{},"next_page_token":"more"}'),
                               (200, None, TAPE.read_bytes())]
        with redirect_stderr(log):
            self.assertEqual(list(alpaca.bars("BTC/USD", "1Day", "a", "b")), self.rows)
        self.assertEqual(request.call_args.args[0]["page_token"], "more")
        self.assertEqual(sleep.call_args_list[1].args, (5,))
        self.assertNotIn("private", log.getvalue())
        for status, header, attempts in [(401, None, 1), (429, "300", 1), (500, None, 4)]:
            request.reset_mock()
            request.side_effect = [(status, header, b"")] * attempts
            with redirect_stderr(log), self.assertRaises(RuntimeError):
                alpaca.get({})
            self.assertEqual(request.call_count, attempts)

    def test_manifest_corruption(self):
        self.ingest(6, self.rows)
        (self.root / "manifest.json").write_bytes(b"{")
        self.command("audit", "CHECKSUM")
        self.assertFalse(self.ingest(7, [], "CHECKSUM").called)

    @patch.object(alpaca, "HTTPSConnection")
    def test_fixed_get(self, connect):
        response = connect.return_value.getresponse.return_value
        response.status = 200
        response.read.return_value = TAPE.read_bytes()
        self.assertEqual(alpaca.get({"symbols": "BTC/USD"})["bars"]["BTC/USD"], self.rows)
        connect.assert_called_once_with("data.alpaca.markets", timeout=15)
        connect.return_value.request.assert_called_once_with(
            "GET", "/v1beta3/crypto/us/bars?symbols=BTC%2FUSD")

    def test_coinbase_catalog_isolation(self):
        args = ["lake", *SYNC, "--dir", str(self.root), "--provider", "coinbase"]
        end = START + 5 * DAY
        with patch("socket.socket", side_effect=AssertionError("offline")), \
                patch.object(cli, "datetime") as clock, patch.object(sys, "argv", args), \
                patch.object(lake.coinbase, "bars", return_value=self.rows) as source, \
                redirect_stdout(io.StringIO()):
            clock.now.return_value = end
            self.assertEqual(cli.main(), 0)
            source.assert_called_once_with("BTC/USD", "1Day", START, end)
            self.assertEqual(cli.main(), 0)
            self.assertEqual(source.call_count, 1)
        exported = json.loads(self.command("export-manifest"))
        entries = exported["series"]
        entry = entries["BTC/USD:1Day"]
        self.assertEqual((entry["source"], entry["feed"]), (lake.coinbase.SOURCE, "exchange"))
        for symbol in ("BTC/USD", "ETH/USD"):
            with self.assertRaises(ValueError):
                lake.sync(self.root, entries, symbol, "1Day", START, end)
        entries["ETH/USD:1Day"] = dict(entry, symbol="ETH/USD", source=alpaca.SOURCE, feed="us")
        lake.publish(self.root, entries)
        self.command("export-manifest", "ERROR")

    def test_coinbase_gap_remains_unscorable(self):
        entries = {}
        with patch.object(lake.coinbase, "bars", return_value=self.rows[1:]):
            lake.sync(self.root, entries, "BTC/USD", "1Day", START, START+5*DAY, "coinbase")
        lake.publish(self.root, entries)
        report = json.loads(self.command("export-manifest", "GAP"))
        self.assertEqual(report["series"]["BTC/USD:1Day"]["gaps"],
                         [[lake.stamp(START), lake.stamp(START+DAY)]])

    def test_common_days_excludes_partial_and_overlapping_gaps(self):
        entries = {k: dict(start=lake.stamp(START), end=lake.stamp(START+10*DAY))
                   for k in ("a", "b")}
        def report(a, b):
            return dict(status="GAP", gaps=[[lake.stamp(START+a*DAY), lake.stamp(START+b*DAY)]])
        reports = {"a": report(1, 2.5), "b": report(2, 3.25)}
        self.assertEqual(lake.common_days(entries, reports), (START+4*DAY, START+10*DAY))
        reports["b"] = report(0, 10)
        with self.assertRaises(ValueError):
            lake.common_days(entries, reports)
        reports["b"] = dict(status="CHECKSUM")
        with self.assertRaises(ValueError):
            lake.common_days(entries, reports)
