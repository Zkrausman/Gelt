"""Offline CLI checks using invented releases and opens only."""
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from research.campaigns import batch21_vintage_macro_signals as batch
from research.campaigns.test_batch21_vintage_macro_signals import three_quarters
from research.datalake import vintage_eval_cli as cli
from research.datalake import vintage_ingest as ingest
from research.datalake.test_vintage_ingest import csv_bytes, monthly, tff_rows, weekly
from research.factory.ledger import decode, digest, encode


def fixture():
    data = three_quarters()
    data["cftc"] = ingest.standard_reports(csv_bytes(tff_rows()), weekly())
    rows, ledger = monthly()
    data["cpi"] = ingest.alfred_cpi_adapter.normalize(encode(rows), ledger)
    return data


class Evaluation(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root = Path(folder.name)
        self.bundle = self.root / "normalized.json"
        self.out = self.root / "result"
        self.raw = encode(fixture())
        self.bundle.write_bytes(self.raw)

    def invoke(self, out, pin=None):
        return subprocess.run(
            [sys.executable, "-B", "-m", cli.__name__, "--bundle", self.bundle,
             "--sha256", pin or digest(self.raw), "--out", out],
            env={}, capture_output=True, check=False)

    def test_reproducible_reports(self):
        other = self.root / "second"
        for target in (self.out, other):
            proc = self.invoke(target)
            self.assertEqual(proc.returncode, 0, proc.stderr)
            self.assertEqual({p.name for p in target.iterdir()}, {"report.json", "report.md"})
        for name in ("report.json", "report.md"):
            self.assertEqual((self.out / name).read_bytes(), (other / name).read_bytes())
        report = decode((self.out / "report.json").read_bytes())
        self.assertEqual(report, dict(batch.evaluate(fixture(), stress=True),
                                      schema="gelt.vintage.eval.v1", normalized_sha256=digest(self.raw)))
        self.assertIs(report["holdout_materialized"], False)
        self.assertIs(report["tier3_locked"], True)
        self.assertEqual(report["cutoff_utc"], "2025-09-11T00:00:00Z")
        self.assertEqual(report["contract_code"], "133741")
        md = (self.out / "report.md").read_text()
        self.assertIn(digest(self.raw), md)
        for label in ("Full", "2023-Q1", "2023-Q2", "2023-Q3"):
            for multiple in (1, 2, 3):
                for sleeve, base in (("BTC", 25), ("GLD+XLE", 5), ("GLD+XLE", 10), ("GLD+XLE", 15)):
                    self.assertEqual(md.count(f"| {label} | {multiple}x | {sleeve} | {multiple*base} |"), 1)
        # CPI was released March 9. A March 10 revision cannot replace the first print.
        etf = report["full"]["1x"]["etf"][0]
        self.assertEqual(etf["trades"][0]["at"], "2023-03-10T13:30:00+00:00")
        self.assertIn("| Full | 1x | GLD+XLE | 5 | 9.8901% |", md)

    def test_markdown_rounds_exact_return(self):
        data = fixture()
        for row in data["btc_opens"]:
            row["BTC"] = "798000000" if row["open_utc"].startswith("2023-03-10") else "802002807"
        raw = encode(data)
        self.bundle.write_bytes(raw)
        cli.run(self.bundle, digest(raw), self.out)
        report = decode((self.out / "report.json").read_bytes())
        self.assertEqual(report["full"]["1x"]["btc"]["net_return"], "7/2000000")
        # Exactly 0.00035%, halfway between two display values. Round to even.
        md = (self.out / "report.md").read_text()
        self.assertEqual(md.split("| Full | 1x | BTC | 25 | ")[1].split(" |")[0], "0.0004%")

    def test_bad_pin_duplicate_key_and_no_overwrite(self):
        proc = self.invoke(self.out, "0"*64)
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn(b"NOT_SCORED", proc.stderr)
        self.assertNotIn(bytes(self.root), proc.stderr)
        self.assertFalse(self.out.exists())
        self.raw = b'{"holdout_materialized":true,' + self.raw[1:]
        self.bundle.write_bytes(self.raw)
        self.assertNotEqual(self.invoke(self.out).returncode, 0)
        self.assertFalse(self.out.exists())
        self.bundle.write_bytes(encode(fixture()))
        self.out.mkdir()
        with self.assertRaisesRegex(ValueError, "existing"):
            cli.run(self.bundle, digest(encode(fixture())), self.out)
        self.assertEqual(list(self.out.iterdir()), [])

    def test_paths_rejected_before_read(self):
        for part in ("x-Sealed-Holdout-btc", "2025-09-11", "prices-20250912.csv",
                     "foo/2026/01/01", "2024/01/2025-09-11", "2025_12_01T120000Z"):
            bad = self.root / part
            for source, out in ((bad, self.out), (self.bundle, bad)):
                with self.subTest(part=part), patch.object(ingest, "checked") as reader:
                    with self.assertRaisesRegex(ValueError, "path"):
                        cli.run(source, digest(self.raw), out)
                    reader.assert_not_called()
        alias = self.root / "link"
        alias.symlink_to(self.bundle)
        with self.assertRaises(OSError):
            cli.run(alias, digest(self.raw), self.out)
        self.assertFalse(self.out.exists())

    def test_reject_before_scoring(self):
        for key, change in (
            (None, dict(cutoff_utc="2025-09-12T00:00:00Z")),
            (None, dict(holdout_materialized=0)), (None, dict(holdout_materialized=True)),
            ("cftc", dict(contract_code="133742", contract_size_btc="0.1")),
            ("cftc", dict(contract_size_btc="0.1")),
            ("cftc", dict(published_utc=ingest.CUTOFF)),
            ("cpi", dict(realtime_start="2025-09-11")),
            ("cpi", dict(realtime_start="2023-02-28")),
            ("btc_opens", dict(open_utc=ingest.CUTOFF)),
            ("etf_opens", dict(open_utc="2025-09-12T13:30:00Z")),
        ):
            data = fixture()
            (data[key][-1] if key else data).update(change)
            raw = encode(data)
            self.bundle.write_bytes(raw)
            with self.subTest(change=change), patch.object(batch, "scores") as scores:
                with self.assertRaises(ValueError):
                    cli.run(self.bundle, digest(raw), self.out)
                scores.assert_not_called()
                self.assertFalse(self.out.exists())


if __name__ == "__main__":
    unittest.main()
