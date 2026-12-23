"""Temporary, invented custodian exports only."""
from argparse import Namespace
from contextlib import redirect_stdout
from io import StringIO
import json
from pathlib import Path
import socket
import tempfile
import unittest
from unittest.mock import patch

from research.campaigns import batch6_v52_trainval as campaign
from research.factory import custodian, projection
from research.factory.ledger import encode, identity
from research.factory.test_custodian import source


class Campaign(unittest.TestCase):
    def setUp(self):
        for name in ("socket", "getaddrinfo", "create_connection"):
            self.enterContext(patch.object(socket, name, side_effect=AssertionError("offline")))
        self.root = Path(self.enterContext(tempfile.TemporaryDirectory())).resolve()
        self.enterContext(patch.object(campaign, "ROOT", self.root / "run"))

    def cli(self, argv, code=2):
        buf = StringIO()
        with redirect_stdout(buf):
            self.assertEqual(campaign.main(list(map(str, argv))), code, buf.getvalue())
        self.assertNotIn(str(self.root), buf.getvalue())
        result = json.loads(buf.getvalue())
        self.assertEqual((result["status"], result["emitted"]), ("NOT_QUALIFIED", 0))
        return result

    def test_freeze_and_no_inputs(self):
        result = self.cli([])
        self.assertEqual(result["trials"], 3)
        self.assertEqual(result["screening"], "NOT_SCORED")
        self.assertEqual(result["family"], "1fb9022dd44f35af9476260b0c413076000bfd4394ed72eeaa579797777d2de2")
        self.assertEqual(result["proposals_sha256"], "1eb9f467ff27f40dfb713701be5c20d2f766a1425294eb8af1d9a231de80f27f")
        self.assertEqual(result["cost_bps"], {s: 25 if s[:3] in ("ETH", "BTC") else 50
                                              for s in campaign.rules.UNIVERSE})
        self.assertEqual(result["stress"], [1, 2, 3])
        self.assertFalse(campaign.ROOT.exists())

    def test_union_and_edge(self):
        day = projection.DAY
        gaps = {"x": [130*day, 130*day+3600], "y": [130*day, 131*day]}
        meta = dict(venue="alpaca", start=day, validation=100*day, end=293*day,
                    trainval=dict.fromkeys(gaps), timeframe="1h", missing_buckets=3,
                    gap_timestamps=gaps)
        evidence = campaign.coverage(meta)
        self.assertEqual(evidence["incomplete_days"], 2)
        self.assertEqual(evidence["clean_days"], 183)
        self.assertEqual(evidence["adjacent_days_upper_bound"], 190)
        self.assertEqual(evidence["missing_by_symbol"], {"x": 2, "y": 2})
        with self.assertRaises(ValueError):
            campaign.coverage(dict(meta, missing_buckets=4))

    def test_one_invented_campaign(self):
        primary, other = self.root / "cb", self.root / "al"
        def export(venue, dest, base=None):
            lake = self.root / venue
            pin = source(lake, venue, "1h", days=850,
                         mutate=(lambda rows: rows.pop(520*24+1)) if base else None,
                         price_at=lambda i, d: 1000 + (10 if d % 16 == 0 else 0))
            return custodian.partition(Namespace(
                lake=lake, out_trainval=dest, out_holdout=None, venue=venue,
                source_sha256=pin, timeframe="1h", primary=primary if base else None,
                primary_sha256=base))["manifest_sha256"]
        pin = export("coinbase", primary)
        overlap = export("alpaca", other, pin)
        refs = dict(paper2agent_sha256="b"*64, corpus=[
            dict(canonical_url=campaign.TREND, topic="trend"),
            dict(canonical_url=campaign.REVERSION, topic="reversion"),
            dict(canonical_url="https://arxiv.org/abs/0000.0001", topic="momentum")])
        brief = self.root / "brief"
        evidence = custodian.diagnostics(Namespace(
            lake=primary, manifest_sha256=pin, references=encode(refs).decode(),
            references_sha256=identity(refs), out_diagnostics=brief))["evidence_sha256"]
        argv = ["--primary", primary, "--primary-pin", pin, "--overlap", other,
                "--overlap-pin", overlap, "--brief", brief / "diagnostics.json", "--brief-pin", evidence]
        with patch.object(projection, "load", side_effect=AssertionError("premature read")):
            self.assertEqual(self.cli(argv)["screening"], "NOT_SCORED")
            self.cli(["--fixture", *argv[:-1], "0"*64])
            refs["corpus"][0]["topic"] = "risk"
            alternate = self.root / "no-trend"
            data = json.loads((brief / "diagnostics.json").read_bytes())
            data.update(refs)
            alternate.write_bytes(encode(data))
            self.cli(["--fixture", *argv[:-3], alternate, "--brief-pin", identity(data)])
        argv.append("--fixture")
        report = self.cli(argv, 0)
        self.assertEqual(report["screening"], "SYNTHETIC_ONLY")
        self.assertEqual(report["coverage"]["missing_buckets"], 1)
        self.assertEqual(len(report["candidates"]), 3)
        for row in report["candidates"]:
            self.assertEqual(report["coverage"]["clean_days"], 162)
            self.assertEqual(row["overlap"]["overlap_days"], 162, row["feature"])
            self.assertEqual(len(row["expectancies"]), 3)
            self.assertEqual(len(row["overlap"]["overlap_expectancies"]), 3)
            self.assertIn("venue_concordance", row["failed_or_unproved"])
        self.assertEqual(report["missing_count"], 0)
        ledger = self.root / "run-fixture" / "ledger.jsonl"
        self.assertEqual([json.loads(line)["event"] for line in ledger.read_text().splitlines()],
                         ["REGISTER", "RESULT"])
        self.assertEqual(self.cli(argv)["reason"], "ATTEMPT_RESERVED")

    def test_turnover_includes_drift_and_liquidation(self):
        panel = {"x": [dict(ts=0, o="1"), dict(ts=3600, o="2", c="2")]}
        with patch.object(campaign.screener, "targets", return_value=[[5000], [5000]]):
            total, sides = campaign.turnover({"symbols": ["x"]}, panel, 0)
        self.assertAlmostEqual(total, 1 + 1/6)
        self.assertEqual(sides, 3)
