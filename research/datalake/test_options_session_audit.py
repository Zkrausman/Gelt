"""Only fabricated collector JSON and calendar arithmetic. No host snapshots."""
from datetime import date, timedelta
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from research.datalake import options_session_audit as audit


DAY = "2025-07-03"
NOW = "2025-07-06T12:00:00Z"
ROOTS = ("SPY", "QQQ", "IBIT")


def quote(root="SPY", dte=14, day=DAY, time="15:00:00", bid="1", strike=100):
    expiry = date.fromisoformat(day) + timedelta(days=dte)
    return dict(symbol=f"{root}{expiry:%y%m%d}C{strike * 1000:08d}", bid=bid, ask="1.25",
                timestamp=day + "T" + time + "Z")


def chain(day=DAY, roots=ROOTS, time="15:00:00"):
    return [quote(root, dte, day, time, "0.00" if dte == 14 else "1")
            for root in roots for dte in (14, 21, 22, 35, 36, 45)]


def write(folder, raw):
    path = folder / (hashlib.sha256(raw).hexdigest() + ".json")
    path.write_bytes(raw)
    path.chmod(0o600)
    return path


def snapshot(folder, rows, day=DAY):
    doc = dict(utc_date=day, feed="indicative", quotes=sorted(rows, key=lambda q: q["symbol"]))
    return write(folder, json.dumps(doc, separators=(",", ":")).encode())


class Calendar(unittest.TestCase):
    def test_session_closes_dst_and_holidays(self):
        # Calendar-only instants. No capture or historical tape for these dates.
        for stamp, day in [
                ("2025-01-09T22:00:00Z", "2025-01-08"),
                ("2025-03-07T20:59:59Z", "2025-03-06"),
                ("2025-03-07T21:00:00Z", "2025-03-07"),
                ("2025-03-10T20:00:00Z", "2025-03-10"),
                ("2025-04-20T12:00:00Z", "2025-04-17"),
                ("2025-07-03T16:59:59.999999999Z", "2025-07-02"),
                ("2025-07-03T17:00:00Z", "2025-07-03"),
                ("2025-07-07T19:59:59Z", "2025-07-03"),
                ("2025-07-07T20:00:00Z", "2025-07-07"),
                ("2025-11-28T17:59:59Z", "2025-11-26"),
                ("2025-11-28T18:00:00Z", "2025-11-28"),
                ("2025-12-25T22:00:00Z", "2025-12-24"),
                ("2026-12-27T22:00:00Z", "2026-12-24"),
                ("2027-12-26T22:00:00Z", "2027-12-23")]:
            with self.subTest(stamp=stamp):
                self.assertEqual(audit.required_session(audit.stage.audit.stamp(stamp)[0]).isoformat(), day)

    def test_no_extrapolation(self):
        for stamp in ("2025-01-01T18:00:00Z", "2028-01-04T22:00:00Z"):
            with self.assertRaises(ValueError):
                audit.required_session(audit.stage.audit.stamp(stamp)[0])


class SessionAudit(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.base = Path(temp.name)
        self.folder = self.base / "invented"
        self.folder.mkdir(mode=0o700)
        self.clock = self.base / "observed-at.txt"

    def clocks(self, *items):
        self.clock.write_text("".join(f"{path.name}={at}\n" for path, at in items))
        self.clock.chmod(0o600)
        return self.clock

    def cli(self, *extra, start=DAY, now=NOW, folder=None, refused=False):
        run = subprocess.run([sys.executable, "-IS", audit.__file__, "--snapshot-dir", folder or self.folder,
                              "--start-date", start, "--as-of-utc", now, *extra], env={}, cwd=self.base,
                             capture_output=True, stdin=subprocess.DEVNULL, timeout=10)
        if refused:
            self.assertNotEqual(run.returncode, 0)
            self.assertEqual(run.stdout, b"")
            self.assertNotIn(b"Traceback", run.stderr)
        else:
            self.assertEqual(run.returncode, 0, run.stderr)
            self.assertEqual(run.stderr, b"")
        return run.stdout

    def test_canonical_cli_bands_and_locks(self):
        path = snapshot(self.folder, chain())
        before = path.read_bytes(), path.stat().st_ctime_ns
        raw = self.cli()
        report = json.loads(raw)
        self.assertEqual(raw, json.dumps(report, sort_keys=True, separators=(",", ":")).encode() + b"\n")
        self.assertEqual(raw, self.cli("--format", "json"))
        self.assertIs(report["tier3_locked"], True)
        self.assertIs(report["activation"], False)
        self.assertEqual(report["options_live_unlock_usd"], "2500.00")
        self.assertEqual(report["required_session"], DAY)
        self.assertEqual(report["required_close_utc"], DAY+"T17:00:00Z")
        self.assertTrue(report["fresh"] and report["complete"])
        self.assertEqual(report["expected_sessions"], 1)
        for root in ROOTS:
            row = report["roots"][root]
            self.assertEqual((row["quotes"], row["zero_bids"], row["zero_bid_ratio"]), (6, 1, "1/6"))
            self.assertEqual(row["duplicate_timestamps"], 0)
            self.assertEqual({k: v["quotes"] for k, v in row["buckets"].items()},
                             {"14-21": 2, "22-35": 2, "36-45": 2})
            self.assertEqual(row["buckets"]["14-21"]["zero_bid_ratio"], "1/2")
        md = self.cli("--format", "markdown")
        self.assertEqual(md, self.cli("--format", "markdown"))
        for text in ("| SPY | 14-21 |", "| IBIT | 36-45 |", "1/6", "tier3_locked: true",
                     'options_live_unlock_usd: "2500.00"', "2025-07-03T17:00:00Z"):
            self.assertIn(text, md.decode())
        self.assertEqual(before, (path.read_bytes(), path.stat().st_ctime_ns))
        self.assertEqual(list(self.folder.iterdir()), [path])

    def test_rewritten_old_capture_cannot_change_freshness(self):
        old = "2025-07-02"
        path = snapshot(self.folder, chain(old), old)
        raw = self.cli(start=old)
        path.write_bytes(path.read_bytes())
        os.utime(path, (4102444800, 4102444800))
        self.assertEqual(self.cli(start=old), raw)
        result = json.loads(raw)
        self.assertFalse(result["fresh"])
        for row in result["roots"].values():
            self.assertEqual(row["latest_session"], old)
            self.assertEqual(row["missing_sessions"], [DAY])

    def test_latest_session_and_historical_gaps_are_independent(self):
        old = "2025-07-01"
        snapshot(self.folder, chain(old, ["SPY"]), old)
        snapshot(self.folder, chain(roots=["SPY", "QQQ"]) + [quote("IBIT")])
        result = audit.evaluate(self.folder, old, NOW)
        self.assertTrue(result["fresh"])
        self.assertFalse(result["complete"])
        self.assertEqual(result["roots"]["SPY"]["missing_sessions"], ["2025-07-02"])
        ibit = result["roots"]["IBIT"]
        self.assertEqual(ibit["missing_sessions"], [old, "2025-07-02"])
        self.assertEqual(ibit["buckets"]["22-35"]["missing_sessions"], [old, "2025-07-02", DAY])
        self.assertIsNone(ibit["buckets"]["22-35"]["zero_bid_ratio"])

    def test_empty_directory_and_christmas_weekend_calendar(self):
        result = json.loads(self.cli(start="2026-12-23", now="2026-12-27T22:00:00Z"))
        self.assertEqual(result["required_close_utc"], "2026-12-24T18:00:00Z")
        self.assertEqual(result["expected_sessions"], 2)
        self.assertFalse(result["fresh"])
        self.assertEqual(result["roots"]["QQQ"]["missing_sessions"], ["2026-12-23", "2026-12-24"])

    def test_weekend_after_last_pinned_friday(self):
        for day in ("2028-01-01", "2028-01-02"):
            result = json.loads(self.cli(start="2027-12-31", now=day + "T12:00:00Z"))
            self.assertEqual(result["required_close_utc"], "2027-12-31T21:00:00Z")
            self.assertEqual(result["roots"]["SPY"]["missing_sessions"], ["2027-12-31"])
        self.cli(start="2027-12-31", now="2028-01-03T21:00:00Z", refused=True)

    def test_invented_christmas_eve_is_due_through_sunday(self):
        # Generate the entire chain here. The date exercises the pinned
        # winter calendar, with no historical data or external paths.
        eve = "2026-12-24"
        path = snapshot(self.folder, chain(eve, time="17:59:59"), eve)
        self.clocks((path, eve + "T18:00:00Z"))
        result = json.loads(self.cli("--observed-at-file", self.clock, start=eve, now="2026-12-27T22:00:00Z"))
        self.assertEqual(result["required_session"], eve)
        self.assertEqual(result["expected_sessions"], 1)
        self.assertTrue(result["fresh"] and result["complete"])
        monday = audit.evaluate(self.folder, eve, "2026-12-28T21:00:00Z", self.clock)
        self.assertFalse(monday["fresh"])
        self.assertEqual(monday["roots"]["SPY"]["missing_sessions"], ["2026-12-28"])

    def test_open_session_cannot_cover_previous_close(self):
        snapshot(self.folder, chain())
        result = audit.evaluate(self.folder, "2025-07-02", DAY+"T16:59:59Z")
        self.assertEqual(result["required_session"], "2025-07-02")
        self.assertEqual(result["excluded"]["outside_window"], 18)
        self.assertFalse(result["fresh"])

    def test_early_close_age_and_overnight_quotes(self):
        rows = [quote("SPY", 14, time="17:00:00"), quote("SPY", 15, time="17:00:00.000000001"),
                quote("SPY", 16, time="13:29:59"), quote("QQQ", 13), quote("IBIT", 16, "2025-07-02")]
        snapshot(self.folder, rows)
        result = audit.evaluate(self.folder, DAY, NOW)
        self.assertEqual(result["excluded"], dict(stale_quote=1, outside_window=0, outside_session=2, below_14_dte=1))
        self.assertFalse(result["fresh"])
        self.assertEqual(result["roots"]["SPY"]["quotes"], 1)
        self.assertEqual(result["roots"]["IBIT"]["missing_sessions"], [DAY])

    def test_clock_quote_age_is_inclusive_at_the_nanosecond(self):
        path = snapshot(self.folder, [quote("SPY"), quote("QQQ", time="14:59:59.999999999")])
        self.clocks((path, DAY+"T15:15:00Z"))
        report = json.loads(self.cli("--observed-at-file", self.clock))
        self.assertEqual(report["clock"], "observed_at")
        self.assertEqual(report["excluded"]["stale_quote"], 1)
        self.assertTrue(report["roots"]["SPY"]["fresh"])
        self.assertFalse(report["roots"]["QQQ"]["fresh"])
        self.clocks((path, DAY+"T17:01:00Z"))
        self.assertFalse(audit.evaluate(self.folder, DAY, NOW, self.clock)["fresh"])

    def test_duplicate_timestamps_are_reported_without_double_counting(self):
        a = snapshot(self.folder, [quote("SPY", bid="0"), quote("QQQ")])
        b = snapshot(self.folder, [quote("SPY", bid="0.00"), quote("IBIT")])
        instant = DAY + "T15:00:01Z"
        self.clocks((b, instant), (a, instant))
        raw = self.cli("--observed-at-file", self.clock)
        self.clocks((a, instant), (b, instant))
        self.assertEqual(self.cli("--observed-at-file", self.clock), raw)
        result = json.loads(raw)
        self.assertEqual(result["duplicate_capture_timestamps"], [dict(timestamp=instant, captures=2)])
        row = result["roots"]["SPY"]
        self.assertEqual((row["duplicate_timestamps"], row["quotes"], row["zero_bid_ratio"]), (1, 1, "1"))
        self.assertEqual(result["roots"]["QQQ"]["duplicate_timestamps"], 0)
        snapshot(self.folder, [quote("SPY", bid="1"), quote("IBIT")])
        self.cli(refused=True)

    def test_future_missing_and_unmatched_clocks(self):
        path = snapshot(self.folder, chain())
        for at in (DAY+"T14:59:59Z", "2025-07-07T15:00:00Z", "2025-07-02T15:00:00Z"):
            self.clocks((path, at))
            self.cli("--observed-at-file", self.clock, refused=True)
        self.clocks((path, DAY+"T15:01:00Z"))
        snapshot(self.folder, chain(roots=["SPY"]))
        self.cli("--observed-at-file", self.clock, refused=True)

    def test_symlinks_and_hardlinks_refused(self):
        path = snapshot(self.folder, chain())
        alias = self.base / "alias"
        alias.symlink_to(self.base)
        self.cli(folder=alias / self.folder.name, refused=True)
        other = self.base / "other"
        other.hardlink_to(path)
        self.cli(refused=True)
        other.unlink()
        path.rename(other)
        path.symlink_to(other)
        self.cli(refused=True)
        path.unlink()
        other.rename(path)
        self.clock.symlink_to(path)
        self.cli("--observed-at-file", self.clock, refused=True)

    def test_malformed_quote_and_bad_digest_refused(self):
        for change in [dict(symbol="XYZ250717C00100000"), dict(symbol="SPY250231P00100000"),
                       dict(bid="NaN"), dict(ask="0.01"), dict(bid=1), dict(extra=True),
                       dict(timestamp="2025-07-04T15:00:00Z"), dict(timestamp="invalid")]:
            with self.subTest(change=change):
                path = snapshot(self.folder, [dict(quote(), **change), quote("QQQ")])
                self.cli(refused=True)
                path.unlink()
        path = snapshot(self.folder, [quote(), quote()])
        self.cli(refused=True)
        path.unlink()
        path = snapshot(self.folder, chain())
        path.write_bytes(path.read_bytes() + b" ")
        self.cli(refused=True)

    def test_malformed_json_and_unsafe_paths(self):
        for raw in (b"{", b"\xff", b'{"utc_date":1,"utc_date":2}', b'{"x":NaN}', b'[]'):
            path = write(self.folder, raw)
            self.cli(refused=True)
            path.unlink()
        with patch.object(audit.stage.Evidence, "directory", side_effect=AssertionError):
            for name in ("sealed-holdout", "gelt-shadow", "2025/09/11", ".env", "gelt-datalake"):
                with self.assertRaises(ValueError):
                    audit.evaluate(self.folder / name, DAY, NOW)


if __name__ == "__main__":
    unittest.main()
