"""Invented quarterly counts only. No providers, prices or historical survey files."""
from decimal import Decimal, Inexact, localcontext
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from research.datalake import sloos_vintage as sloos
from research.factory.ledger import decode, encode


def release(obs, known, veto=True):
    return dict(obs_date=obs, known_at_utc=known+"T18:00:00Z", release_kind="initial",
                respondents=20, tightened=4 if veto else 3, eased=2, stronger=1, weaker=3)


def fixture():
    return dict(schema="gelt.sloos.vintage.v1", cutoff_utc="2025-09-11T00:00:00Z",
                holdout_materialized=False, releases=[
                    release("2021-03-31", "2021-05-03"),
                    release("2021-06-30", "2021-08-02"),
                    release("2021-09-30", "2021-11-01", False),
                    release("2021-12-31", "2022-02-01"),
                    release("2022-03-31", "2022-05-02", False),
                    release("2022-06-30", "2022-08-01")])


class Readiness(unittest.TestCase):
    def test_public_release_is_exclusive(self):
        data = fixture()
        for when in ("2022-07-01T00:00:00Z", "2022-08-01T18:00:00Z"):
            report = sloos.evaluate(data, as_of_utc=when)
            self.assertEqual(len(report["readings"]), 5)
            self.assertEqual(report["veto_episode_count"], 2)
            self.assertIs(report["ready_for_preregistered_screen"], False)
        after = sloos.evaluate(data, as_of_utc="2022-08-01T18:00:00.000001Z")
        self.assertIs(after["ready_for_preregistered_screen"], True)
        self.assertEqual(after["episode_releases_utc"], [
            "2021-05-03T18:00:00Z", "2022-02-01T18:00:00Z", "2022-08-01T18:00:00Z"])
        self.assertEqual(sloos.evaluate(data, as_of_utc="2021-05-03T18:00:00Z")["readings"], [])

    def test_distinct_runs_and_release_year(self):
        data = fixture()
        rows = data["releases"]
        # A missing quarter supplies no evidence that a veto ended.
        report = sloos.evaluate(dict(data, releases=[rows[0], rows[3], rows[5]]))
        self.assertEqual(report["veto_episode_count"], 1)
        self.assertFalse(report["ready_for_preregistered_screen"])
        self.assertFalse(sloos.evaluate(dict(data, releases=[]))["ready_for_preregistered_screen"])
        # A 2022 observation published in 2023 cannot satisfy the 2022 requirement.
        data["releases"] = rows[:3] + [
            release("2022-12-31", "2023-02-01"), release("2023-03-31", "2023-05-01", False),
            release("2023-06-30", "2023-08-01")]
        result = sloos.evaluate(data)
        self.assertEqual(result["veto_episode_count"], 3)
        self.assertFalse(result["has_2022_episode"])
        self.assertFalse(result["ready_for_preregistered_screen"])

    def test_exact_indices_and_strict_boundary(self):
        data = fixture()
        rows = data["releases"]
        rows[0].update(respondents=3, tightened=2, eased=1, stronger=0, weaker=1)
        rows[1].update(weaker=2)  # D == -5
        rows[-1].update(respondents=999999999999999999, tightened=50000000000000000,
                        eased=0, stronger=0, weaker=50000000000000000)
        with localcontext() as ctx:
            ctx.prec = 2
            ctx.traps[Inexact] = True
            readings = sloos.evaluate(data)["readings"]
        self.assertEqual(readings[0]["T"], dict(numerator="100", denominator="3", decimal="33."+"3"*48))
        self.assertEqual(readings[0]["D"]["decimal"], "-33."+"3"*48)
        self.assertEqual(readings[1]["D"]["decimal"], "-5")
        self.assertEqual(readings[2]["T"]["decimal"], "5")
        self.assertEqual([r["veto"] for r in readings], [True, False, False, True, False, True])

    def test_fee_inclusive_round_trip(self):
        fees = sloos.breakeven()
        self.assertEqual((fees["base_side_bps"], fees["multiple"], fees["stressed_side_bps"]), ("25", 2, "50"))
        gross = fees["gross_breakeven_bps"]
        self.assertEqual(gross["decimal"], "100.50251256281407035175879396984924623115577889447")
        for base in ("0", "12.5", "25", "49.0001"):
            result = sloos.breakeven(base)["gross_breakeven_bps"]
            r = Decimal(base)*2/10000
            self.assertEqual((Decimal(result["numerator"])+10000*Decimal(result["denominator"]))*(1-r),
                             10000*Decimal(result["denominator"])*(1+r))
        for bad in ("-1", "+1", "5000", "NaN", "Infinity", "1e2", "25 ", "", None, True, 25):
            with self.subTest(bad=bad), self.assertRaises(ValueError):
                sloos.breakeven(bad)

    def test_counts_and_provenance(self):
        for key in sloos.COUNTS:
            for value in (-1, None, True, "1", "NaN", 10**18):
                data = fixture()
                data["releases"][0][key] = value
                with self.subTest(key=key, value=value), self.assertRaises(ValueError):
                    sloos.evaluate(data)
        for change in (dict(respondents=0), dict(tightened=19), dict(weaker=20),
                       dict(release_kind="revision"), dict(extra=True)):
            data = fixture()
            data["releases"][0].update(change)
            with self.assertRaises(ValueError):
                sloos.evaluate(data)
        for field in sloos.FIELDS:
            data = fixture()
            del data["releases"][0][field]
            with self.assertRaises(ValueError):
                sloos.evaluate(data)

    def test_strictly_ordered_publications_and_quarters(self):
        data = fixture()
        for day in ("2022-08-01", "2022-08-02"):
            data["releases"][-2] = release("2022-03-31", day, False)
            with self.assertRaises(ValueError):
                sloos.evaluate(data)
        data = fixture()
        data["releases"][-1] = release("2022-03-31", "2022-08-01")
        with self.assertRaises(ValueError):
            sloos.evaluate(data)

    def test_order_cutoff_and_late_hidden_rows(self):
        for change in (dict(obs_date="2022-03-30"), dict(obs_date="2021-03-31"),
                       dict(known_at_utc="2022-05-02T18:00:00Z"), dict(known_at_utc="2022-06-29T18:00:00Z"),
                       dict(known_at_utc="2022-08-01"), dict(known_at_utc="2022-08-01T18:00:00+00:00"),
                       dict(known_at_utc=sloos.CUTOFF_TEXT), dict(obs_date="2025-09-11")):
            data = fixture()
            data["releases"][-1].update(change)
            with self.subTest(change=change), self.assertRaises(ValueError):
                sloos.evaluate(data, as_of_utc="2021-08-03T00:00:00Z")
        for change in (dict(holdout_materialized=0), dict(holdout_materialized=True),
                       dict(cutoff_utc="2025-09-12T00:00:00Z"), dict(schema="other")):
            with self.assertRaises(ValueError):
                sloos.evaluate(dict(fixture(), **change))
        with self.assertRaises(ValueError):
            sloos.evaluate(fixture(), as_of_utc=sloos.CUTOFF_TEXT)


class LocalInput(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.path = Path(folder.name)/"survey.json"
        self.raw = encode(fixture())
        self.path.write_bytes(self.raw)

    def test_paths_before_read(self):
        for name in ("SEALED-HOLDOUT-a", "x-sealed-holdout-b", "a2025-09-11.json",
                     "2026/01/01", "sample-20250912.csv", "2025_12_24"):
            with self.subTest(name=name), patch.object(sloos, "read") as reader, self.assertRaises(ValueError):
                sloos.load(self.path.parent/name)
            reader.assert_not_called()
        alias = self.path.with_name("alias")
        alias.symlink_to(self.path)
        with self.assertRaises(OSError):
            sloos.load(alias)

    def cli(self, *args, code=0):
        proc = subprocess.run([sys.executable, "-B", "-m", sloos.__name__, "--input", self.path, *args],
                              env={}, stdin=subprocess.DEVNULL, capture_output=True, timeout=10)
        self.assertEqual(proc.returncode, code, proc.stderr)
        self.assertEqual(proc.stderr, b"")
        return decode(proc.stdout)

    def test_cli_offline_and_repeatable(self):
        with patch("socket.socket", side_effect=AssertionError), patch.object(Path, "home", side_effect=AssertionError):
            report = sloos.load(self.path)
        self.assertEqual(self.cli(), report)
        self.assertEqual(self.cli(), report)
        self.assertTrue(report["tier3_locked"])
        self.assertFalse(report["holdout_materialized"])
        self.assertEqual(report["status"], "NOT_QUALIFIED")
        self.assertEqual(self.cli("--base-side-bps", "12.5")["fees"]["stressed_side_bps"], "25.0")
        self.assertFalse(self.cli("--as-of-utc", "2022-08-01T18:00:00Z")["ready_for_preregistered_screen"])

    def test_duplicate_flags_cannot_hide_restricted_inputs(self):
        proc = subprocess.run([sys.executable, "-B", "-m", sloos.__name__, "--input",
                               "SEALED-HOLDOUT-a", "--input", self.path], env={}, capture_output=True, timeout=10)
        self.assertEqual(proc.returncode, 2)
        self.assertEqual(proc.stdout, b"")

    def test_invalid_wire_fails_closed(self):
        for bad in (b'{"holdout_materialized":true,'+self.raw[1:], b'{}', b'not json',
                    self.raw.replace(b'"respondents":20', b'"respondents":20.0'),
                    self.raw.replace(b'"respondents":20', b'"respondents":NaN')):
            self.path.write_bytes(bad)
            result = self.cli(code=1)
            self.assertFalse(result["ready_for_preregistered_screen"])
            self.assertNotIn("readings", result)


if __name__ == "__main__":
    unittest.main()
