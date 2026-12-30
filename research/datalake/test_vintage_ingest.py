"""Invented release records and prices only, including both offline CLIs."""
from copy import deepcopy
import csv
from fractions import Fraction
from io import BytesIO, StringIO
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
from research.datalake import vintage_fetch as fetch
from research.datalake import vintage_ingest as ingest
from research.datalake.test_vintage_fetch import JULY, Response, attestation, position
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

    def test_sign_reversal_rejected_before_normalization(self):
        # Each contract starts with zero net positions in the prior report.
        standard = tff_rows()
        micro = [dict(r, CFTC_Contract_Market_Code="133742",
                      Market_and_Exchange_Names="MICRO BITCOIN - CHICAGO MERCANTILE EXCHANGE",
                      Open_Interest_All="1000") for r in standard]
        for rows, longs, shorts in ((standard, (20, 10), (20, 30)), (micro, (100, 500), (100, 100))):
            for row, long, short in zip(rows, longs, shorts, strict=True):
                row[tff.COUNTS["long"]] = str(long)
                row[tff.COUNTS["short"]] = str(short)

        def delta(*series):
            def share(rows):
                def total(key):
                    return sum(int(row[tff.COUNTS[key]]) for row in rows)
                return Fraction(total("long")-total("short"), total("open_interest"))
            prior, latest = map(share, zip(*series, strict=True))
            return latest-prior

        self.assertEqual(delta(standard), Fraction(-20, 100))
        self.assertEqual(delta(micro), Fraction(40, 100))
        self.assertEqual(delta(standard, micro), Fraction(19, 55))
        reports = weekly()
        reports[0].update(short=20)
        reports[1].update(long=10, short=30)
        negative = ingest.standard_reports(csv_bytes(standard), reports)
        scored = batch.evaluate(dict(prices(), cftc=negative, cpi=[], cutoff_utc=ingest.CUTOFF,
                                     holdout_materialized=False))
        self.assertEqual(scored["btc"]["trades"], [])
        for rows in (standard+micro, micro+standard, micro, [standard[0], micro[1]],
                     standard+[dict(micro[0], CFTC_Contract_Market_Code="133741")]):
            with patch.object(tff, "normalize") as normalize, self.assertRaisesRegex(ValueError, "standard"):
                ingest.standard_reports(csv_bytes(rows), reports)
            normalize.assert_not_called()
        self.cftc.write_bytes(csv_bytes(standard+micro))
        self.manifest.update(cftc_sha256=digest(self.cftc.read_bytes()), cftc_reports=reports)
        self.ledger.write_bytes(encode(self.manifest))
        self.cli(success=False)
        self.assertFalse(self.out.exists())

    def test_manifest_boundary_is_exact(self):
        for change in (dict(cutoff_utc="2025-09-11"), dict(cutoff_utc="2025-09-10T00:00:00Z"),
                       dict(holdout_materialized=0), dict(holdout_materialized="false")):
            original = self.manifest
            self.manifest = dict(original, **change)
            self.ledger.write_bytes(encode(self.manifest))
            self.cli(success=False)
            self.assertFalse(self.out.exists())
            self.manifest = original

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
        normalized = decode(raw)
        self.assertEqual(normalized["cutoff_utc"], "2025-09-11T00:00:00Z")
        self.assertIs(normalized["holdout_materialized"], False)
        self.assertEqual([(r["contract_code"], r["contract_size_btc"]) for r in normalized["cftc"]],
                         [("133741", "5")]*2)
        self.assertEqual(result, batch.evaluate(normalized))
        self.assertEqual(result["evidence"], "SUPPLIED_UNVERIFIED")
        self.assertEqual(result["status"], "NOT_QUALIFIED")
        for book in [result["btc"], *result["etf"]]:
            self.assertEqual(book["trips"], 1)
            self.assertTrue(book["trades"][0]["at"].startswith("2023-03-10T"))

    def test_fetch_to_ingest_and_batch21(self):
        stage = self.root/"stage"
        supplied = encode(dict(cutoff_utc=ingest.CUTOFF, holdout_materialized=False,
                               cftc_reports=weekly(), cpi_ledger=monthly()[1]))
        reports = [dict(position(), report_date_as_yyyy_mm_dd=day+"T00:00:00.000",
                        lev_money_positions_long=count, lev_money_positions_short="10")
                   for day, count in (("2023-02-28", "20"), ("2023-03-07", "40"))]
        responses = [Response(encode(reports))]
        for row in monthly()[0][2:]:
            column = "CPIAUCNS_"+row["realtime_start"].replace("-", "")
            responses.append(Response(csv_bytes([{"observation_date": row["observation_date"],
                                                  column: row["value"]}])))
        with patch.object(fetch, "HTTPSConnection") as https, patch("sys.stdin") as stdin, \
                patch("sys.stdout", new_callable=StringIO) as stdout:
            stdin.buffer = BytesIO(supplied)
            https.return_value.getresponse.side_effect = responses
            fetch.main(["--out", str(stage), "--evidence-sha256", digest(supplied)])
            pin = stdout.getvalue().strip()
        proc = subprocess.run([sys.executable, "-B", "-m", ingest.__name__,
                               "--manifest", stage/"releases.json", "--manifest-sha256", pin,
                               "--cftc", stage/"tff.csv", "--alfred", stage/"alfred.json",
                               "--opens", self.opens, "--opens-sha256", digest(self.opens.read_bytes()),
                               "--out", self.out], check=True, capture_output=True)
        receipt = decode(proc.stdout)
        self.assertEqual(receipt["inputs_sha256"]["manifest"], pin)
        self.assertIs(receipt["holdout_materialized"], False)
        raw = (self.out/"normalized.json").read_bytes()
        self.assertEqual(digest(raw), receipt["normalized_sha256"])
        result = decode(subprocess.run([sys.executable, "-B", "-m", batch.__name__, "--stdin"],
                                      input=raw, check=True, capture_output=True).stdout)
        self.assertEqual(result["status"], "NOT_QUALIFIED")
        self.assertTrue(result["tier3_locked"])
        for book in [result["btc"], *result["etf"]]:
            self.assertTrue(book["trades"][0]["at"].startswith("2023-03-10T"))

    def test_repinning_adjacent_cpi_value_cannot_replace_original(self):
        stage = self.root/"stage"
        with patch.object(fetch, "HTTPSConnection") as https:
            https.return_value.getresponse.side_effect = [Response(encode([position()])), Response(JULY)]
            fetch.stage(encode(attestation()),
                        "898d6a34ab9e24caff1929d07aeb9edf0d51390d97a3ad7d118588a6352c13a9", stage)
        self.cftc, self.alfred, self.ledger = stage/"tff.csv", stage/"alfred.json", stage/"releases.json"
        self.manifest = decode(self.ledger.read_bytes())
        self.assertEqual(self.manifest["cftc_reports"][0]["published_utc"], "2025-01-13T20:30:00Z")
        self.alfred.write_bytes(self.alfred.read_bytes().replace(b"323.048", b"322.561"))
        self.manifest["alfred_sha256"] = digest(self.alfred.read_bytes())
        self.ledger.write_bytes(encode(self.manifest))
        self.cli(success=False)
        self.assertFalse(self.out.exists())

    def test_no_open_fabrication_or_overwrite(self):
        initial = self.cli()
        self.assertFalse(initial["includes_opens"])
        raw = (self.out/"normalized.json").read_bytes()
        self.assertEqual(set(decode(raw)), {"cutoff_utc", "holdout_materialized", "cftc", "cpi"})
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
