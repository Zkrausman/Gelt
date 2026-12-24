"""Invented release records and prices only, including both offline CLIs."""
from copy import deepcopy
import csv
from fractions import Fraction
from io import StringIO
import os
from pathlib import Path
import stat
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from research.campaigns import batch21_vintage_macro_signals as batch
from research.datalake import alfred_cpi_adapter as alfred
from research.datalake import cftc_tff_adapter as tff
from research.datalake import vintage_ingest as ingest
from research.factory.ledger import decode, digest, encode


def csv_bytes(rows):
    stream = StringIO(newline="")
    writer = csv.DictWriter(stream, fieldnames=list(rows[0]))
    writer.writeheader()
    writer.writerows(rows)
    return stream.getvalue().encode()


def weekly():
    return [dict(report_date="2023-02-28", published_utc="2023-03-03T20:30:00Z",
                 long=20, short=10, open_interest=100, evidence="actual_initial_publication"),
            dict(report_date="2023-03-07", published_utc="2023-03-09T20:30:01.125Z",
                 long=40, short=10, open_interest=100, evidence="actual_initial_publication")]


def tff_rows():
    rows = []
    for report in weekly():
        rows.append({
            "Market_and_Exchange_Names": "BITCOIN - CHICAGO MERCANTILE EXCHANGE",
            "As_of_Date_In_Form_YYMMDD": report["report_date"].replace("-", "")[2:],
            "Report_Date_as_YYYY-MM-DD": report["report_date"],
            "CFTC_Contract_Market_Code": "133741", "FutOnly_or_Combined": "FutOnly",
            "Open_Interest_All": "   100", "Dealer_Positions_Long_All": "80",
            "Lev_Money_Positions_Long_All": str(report["long"]),
            "Lev_Money_Positions_Short_All": "10",
        })
    return rows


def monthly():
    values = {"2022-11": "103", "2023-02": "104.000"}
    rows = []
    for index in range(16):
        year, month = divmod(2021*12+10+index, 12)
        period = f"{year}-{month+1:02d}"
        release = f"{year+(month+1)//12}-{(month+1)%12+1:02d}-09"
        rows.append(dict(observation_date=period+"-01", realtime_start=release,
                         value=values.get(period, "100")))
    ledger = dict(series_id="CPIAUCNS", first_month="2021-11-01", last_month="2023-02-01",
                  first_prints=deepcopy(rows))
    # A same-month revision, then a later one, deliberately preceding the original.
    return [dict(rows[-1], realtime_start="2023-03-10", value="999"),
            dict(rows[-1], realtime_start="2023-04-21", value="777"), *rows], ledger


def prices():
    return dict(btc_opens=[dict(open_utc=f"2023-03-{day:02d}T00:00:00Z", BTC="100")
                           for day in range(9, 12)],
                etf_opens=[dict(open_utc=instant, GLD="100", XLE="50") for instant in
                           ("2023-03-09T14:30:00Z", "2023-03-10T14:30:00Z",
                            "2023-03-13T13:30:00Z")])


class Reports(unittest.TestCase):
    def test_cme_only_exact_publication(self):
        rows = tff_rows()
        other = dict(rows[0], CFTC_Contract_Market_Code="123456",
                     Market_and_Exchange_Names="ANOTHER, CONTRACT")
        out = tff.normalize(csv_bytes([other, *reversed(rows)]), weekly())
        self.assertEqual(len(out), 2)
        self.assertEqual(out[-1]["published_utc"], "2023-03-09T20:30:01.125Z")
        series = batch.cftc.parse(out)
        self.assertIsNone(series.delta(batch.cftc.utc("2023-03-09T20:30:01.125Z")))
        self.assertEqual(series.delta(batch.cftc.utc("2023-03-09T20:30:01.125001Z")), Fraction(1, 5))

    def test_missing_synthetic_and_ambiguous_publication(self):
        first, last = weekly()
        for records in ([], [first], [first, last, last], [first, dict(last, long=39)],
                        [first, dict(last, evidence="scheduled")], [first, dict(last, evidence="derived")],
                        [last, dict(first, published_utc=last["published_utc"])],
                        [last, dict(first, published_utc="2023-03-10T12:01:00Z")]):
            with self.assertRaises(ValueError):
                tff.normalize(csv_bytes(tff_rows()), records)
        for bad in (None, "", "2023-03-07T20:30:00Z", "2023-03-09", "2023-03-10T00:00:00Z",
                    "2023-03-09T20:30:01", "2025-09-11T00:00:00Z", "2025-09-11T10:20:00Z"):
            with self.subTest(bad=bad), self.assertRaises(ValueError):
                tff.normalize(csv_bytes(tff_rows()), [first, dict(last, published_utc=bad)])

    def test_even_unselected_contracts_must_precede_cutoff(self):
        rows = tff_rows()
        other = dict(rows[0], CFTC_Contract_Market_Code="123456",
                     Market_and_Exchange_Names="OTHER", As_of_Date_In_Form_YYMMDD="250911")
        other[tff.DATE] = "2025-09-11"
        with self.assertRaisesRegex(ValueError, "cutoff"):
            tff.normalize(csv_bytes([*rows, other]), weekly())

    def test_report_boundaries(self):
        for key, bad in ((tff.NAME, "MICRO BITCOIN"), (tff.CONTRACT, "123456"),
                         (tff.DATE, "2025-09-11"), (tff.SHORT_DATE, "230311"),
                         ("FutOnly_or_Combined", "Combined"), (tff.COUNTS["long"], "-1"),
                         (tff.COUNTS["short"], "2.5"), (tff.COUNTS["open_interest"], "1e3")):
            rows = tff_rows()
            rows[-1][key] = bad
            with self.subTest(key=key), self.assertRaises(ValueError):
                tff.normalize(csv_bytes(rows), weekly())
        for count in (0, 39):
            rows, reports = tff_rows(), weekly()
            rows[-1][tff.COUNTS["open_interest"]] = count
            reports[-1]["open_interest"] = count
            with self.assertRaisesRegex(ValueError, "open interest"):
                tff.normalize(csv_bytes(rows), reports)
        rows = tff_rows()
        for raw in (csv_bytes(rows[:1]), csv_bytes(rows*2),
                    csv_bytes(rows).replace(b"Dealer_Positions_Long_All", b"Open_Interest_All"),
                    csv_bytes(rows)+b"short,row\n"):
            with self.assertRaises(ValueError):
                tff.normalize(raw, weekly())

    def test_first_print_csv_json_and_availability(self):
        rows, ledger = monthly()
        output = alfred.normalize(csv_bytes(rows), ledger)
        self.assertEqual(output, alfred.normalize(encode(rows[::-1]), ledger))
        self.assertEqual(output, alfred.normalize(encode(dict(series_id="CPIAUCNS", observations=rows)), ledger))
        self.assertEqual(len(output), 16)
        self.assertEqual(output[-1]["value"], "104.000")
        self.assertTrue(all(r["release_kind"] == "initial" for r in output))
        book = batch.cpi.parse(output)
        on = book.as_of(batch.cftc.utc("2023-03-09T23:59:59Z"))
        self.assertIsNone(on)  # Earlier history lacks the oldest comparison month.
        next_day = book.as_of(batch.cftc.utc("2023-03-10T00:00:00Z"))
        self.assertEqual((next_day.yoy, next_day.prior_yoy), (Fraction(1, 25), Fraction(3, 100)))

    def test_optional_vintage_end(self):
        rows, ledger = monthly()
        expected = alfred.normalize(encode(rows), ledger)
        for row in rows:
            row["realtime_end"] = row["realtime_start"]
        rows[0]["realtime_end"] = "2023-04-20"
        self.assertEqual(alfred.normalize(csv_bytes(rows), ledger), expected)
        self.assertEqual(alfred.normalize(encode(rows[::-1]), ledger), expected)
        for bad in ("2023-03-09", "2023-04-21", "2025-09-11", "9999-12-31", "", None):
            with self.subTest(end=bad), self.assertRaises(ValueError):
                alfred.normalize(encode([dict(rows[0], realtime_end=bad), *rows[1:]]), ledger)

    def test_independent_coverage(self):
        rows, ledger = monthly()
        # A same-month revision alone still fits the downstream date check.
        for partial in (rows[:-1], rows[:5]+rows[6:], rows+[rows[0]],
                        rows+[dict(rows[-1], value="105")],
                        rows[:-1]+[dict(rows[-1], value="104.01")]):
            with self.assertRaises(ValueError):
                alfred.normalize(encode(partial), ledger)
        for bad in (dict(ledger, series_id="CPIAUCSL"), dict(ledger, first_prints=rows[3:]),
                    dict(ledger, first_prints=rows[3:]+[rows[-1]]),
                    dict(ledger, first_prints=rows[2:-1]+[rows[0]])):
            with self.assertRaises(ValueError):
                alfred.normalize(encode(rows), bad)

    def test_invalid_even_if_revision_discarded(self):
        rows, ledger = monthly()
        for change in (dict(realtime_start=""), dict(realtime_start=None), dict(realtime_start="2023-02-01"),
                       dict(realtime_start="2023-01-31"), dict(realtime_start="2025-09-11"),
                       dict(observation_date="2025-10-01"), dict(value="NaN"), dict(value=1),
                       dict(value="0"), dict(series_id="CPIAUCSL")):
            with self.subTest(change=change), self.assertRaises(ValueError):
                alfred.normalize(encode([dict(rows[0], **change), *rows[1:]]), ledger)
        del rows[0]["realtime_start"]
        with self.assertRaises(ValueError):
            alfred.normalize(encode(rows), ledger)
        with self.assertRaises(ValueError):
            alfred.normalize(encode(rows).replace(b'"value":', b'"value":"0","value":', 1), ledger)


class Ingest(unittest.TestCase):
    def setUp(self):
        self.root = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.out = self.root / "new"
        self.cftc = self.root / "FinFut23.txt"
        self.alfred = self.root / "CPIAUCNS.csv"
        self.ledger = self.root / "releases.json"
        self.opens = self.root / "opens.json"
        self.cftc.write_bytes(csv_bytes(tff_rows()))
        rows, ledger = monthly()
        self.alfred.write_bytes(csv_bytes(rows))
        self.opens.write_bytes(encode(prices()))
        self.manifest = dict(schema="gelt.vintage.releases.v1", cutoff_utc="2025-09-11T00:00:00Z",
                             holdout_materialized=False, cftc_sha256=digest(self.cftc.read_bytes()),
                             alfred_sha256=digest(self.alfred.read_bytes()), cftc_reports=weekly(),
                             cpi_ledger=ledger)
        self.ledger.write_bytes(encode(self.manifest))

    def cli(self, *extra, success=True):
        args = [sys.executable, "-B", "-m", ingest.__name__, "--manifest", self.ledger,
                "--manifest-sha256", digest(encode(self.manifest)), "--cftc", self.cftc,
                "--alfred", self.alfred, "--out", self.out, *extra]
        proc = subprocess.run(args, capture_output=True, check=False)
        if success:
            self.assertEqual(proc.returncode, 0, proc.stderr)
            return decode(proc.stdout)
        self.assertNotEqual(proc.returncode, 0)
        self.assertEqual(proc.stdout, b"")
        self.assertNotIn(str(self.root).encode(), proc.stderr)

    def test_direct_batch21_stdin(self):
        receipt = self.cli("--opens", self.opens, "--opens-sha256", digest(self.opens.read_bytes()))
        raw = (self.out/"normalized.json").read_bytes()
        self.assertEqual(receipt, decode((self.out/"manifest.json").read_bytes()))
        self.assertEqual(receipt["normalized_sha256"], digest(raw))
        self.assertEqual(receipt["cutoff_utc"], "2025-09-11T00:00:00Z")
        self.assertIs(receipt["holdout_materialized"], False)
        self.assertTrue(receipt["tier3_locked"])
        self.assertEqual(receipt["route"], "ROUTE_SHADOW_ONLY")
        self.assertEqual(stat.S_IMODE(self.out.stat().st_mode), 0o700)
        for name in ("normalized.json", "manifest.json"):
            self.assertEqual(stat.S_IMODE((self.out/name).stat().st_mode), 0o600)
        proc = subprocess.run([sys.executable, "-B", "-m", batch.__name__, "--stdin"],
                              input=raw, check=True, capture_output=True)
        result = decode(proc.stdout)
        self.assertEqual(result, batch.evaluate(decode(raw)))
        self.assertEqual(result["evidence"], "SUPPLIED_UNVERIFIED")
        self.assertEqual(result["status"], "NOT_QUALIFIED")
        for book in [result["btc"], *result["etf"]]:
            self.assertEqual(book["trips"], 1)
            self.assertTrue(book["trades"][0]["at"].startswith("2023-03-10T"))

    def test_no_open_fabrication_or_overwrite(self):
        initial = self.cli()
        self.assertFalse(initial["includes_opens"])
        raw = (self.out/"normalized.json").read_bytes()
        self.assertEqual(set(decode(raw)), {"cftc", "cpi"})
        self.cli(success=False)
        self.assertEqual(raw, (self.out/"normalized.json").read_bytes())
        self.out = self.root/"second"
        self.assertEqual(initial, self.cli())
        self.assertEqual(raw, (self.out/"normalized.json").read_bytes())

    def test_unpinned_incomplete_or_unsafe(self):
        for path in (self.ledger, self.cftc, self.alfred):
            original = path.read_bytes()
            path.write_bytes(original+b" ")
            self.cli(success=False)
            path.write_bytes(original)
        self.cli("--opens", self.opens, success=False)
        later = prices()
        later["btc_opens"][-1]["open_utc"] = "2025-09-11T00:00:00Z"
        self.opens.write_bytes(encode(later))
        self.cli("--opens", self.opens, "--opens-sha256", digest(self.opens.read_bytes()), success=False)
        other = self.root/"other"
        self.alfred.rename(other)
        self.alfred.symlink_to(other)
        self.cli(success=False)
        self.assertFalse(self.out.exists())

    def test_no_partial_output(self):
        with patch.object(os, "fsync", side_effect=[None, OSError("interrupted")]):
            with self.assertRaises(OSError):
                ingest.publish(self.out, b"first", b"second")
        self.assertFalse(self.out.exists())
        self.manifest["holdout_materialized"] = True
        self.ledger.write_bytes(encode(self.manifest))
        self.cli(success=False)
        self.assertFalse(self.out.exists())

    def test_no_network(self):
        # Trigger the audit hook before parsing arguments or opening any files.
        code = ("import argparse,runpy,socket; "
                "argparse.ArgumentParser.parse_args=lambda *a:socket.socket(); "
                f"runpy.run_module('{ingest.__name__}',run_name='__main__')")
        proc = subprocess.run([sys.executable, "-B", "-c", code], capture_output=True)
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn(b"network disabled", proc.stderr)


if __name__ == "__main__":
    unittest.main()
