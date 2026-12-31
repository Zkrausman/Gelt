"""Independent 2027 core-session boundaries and crypto continuity controls."""
from contextlib import redirect_stderr, redirect_stdout
from datetime import date, datetime, timedelta, timezone
import importlib.util
import io
import json
from pathlib import Path
import subprocess
import sys
import unittest
from unittest.mock import patch


# Support direct -IS execution, isolated unittest discovery and package imports.
SCRIPT = Path(__file__).with_name("nyse_2027_calendar_audit.py")
spec = importlib.util.spec_from_file_location("nyse_2027_calendar_audit", SCRIPT)
calendar = importlib.util.module_from_spec(spec)
spec.loader.exec_module(calendar)

REOPEN = {
    "01-01": "01-04", "01-18": "01-19", "02-15": "02-16", "03-26": "03-29",
    "05-31": "06-01", "06-18": "06-21", "07-05": "07-06", "09-06": "09-07",
    "11-25": "11-26", "12-24": "12-27",
}


def check(at, state, utc_day=None):
    due = (utc_day or at[:10]) + "T00:00:00Z"
    return calendar.audit(at, state, state, due, due)


class CalendarTest(unittest.TestCase):
    def test_holidays_through_first_reopen(self):
        for holiday, reopen in REOPEN.items():
            day = date.fromisoformat("2027-" + holiday)
            until = date.fromisoformat("2027-" + reopen)
            with self.subTest(holiday=holiday):
                while day < until:
                    row = check(str(day), "closed")
                    self.assertEqual(row["session"], "closed")
                    self.assertIsNone(row["open_utc"])
                    self.assertIsNone(row["close_utc"])
                    day += timedelta(days=1)
                row = check(str(until), "open")
                self.assertEqual(row["session"], "early-close" if reopen == "11-26" else "regular")

    def test_every_session_and_weekend_against_utc_schedule(self):
        tick = timedelta(microseconds=1)
        for offset in range(365):
            day = date(2027, 1, 1) + timedelta(days=offset)
            md = day.strftime("%m-%d")
            with self.subTest(day=day):
                if day.weekday() >= 5 or md in REOPEN:
                    self.assertEqual(check(f"{day}T16:00:00Z", "closed")["session"], "closed")
                    continue
                dst = "03-14" < md < "11-07"
                opening = f"{day}T{'13' if dst else '14'}:30:00Z"
                hour = 18 if md == "11-26" else 20 if dst else 21
                closing = f"{day}T{hour}:00:00Z"
                row = check(opening, "open")
                self.assertEqual(row["open_utc"], opening)
                self.assertEqual(row["close_utc"], closing)
                self.assertEqual(row["session"], "early-close" if md == "11-26" else "regular")
                for edge, before, after in ((opening, "closed", "open"), (closing, "open", "closed")):
                    previous = datetime.fromisoformat(edge.replace("Z", "+00:00")) - tick
                    check(previous.isoformat(), before)
                    check(edge, after)
                    with self.assertRaises(ValueError):
                        check(edge, before)

    def test_daylight_saving_gap_fold_and_adjacent_sessions(self):
        for md, hour in (("03-12", 14), ("03-15", 13), ("11-05", 13), ("11-08", 14)):
            row = check("2027-" + md, "open")
            self.assertEqual(row["open_utc"], f"2027-{md}T{hour}:30:00Z")
        for local, utc in (("03-14T01:59:59-05:00", "03-14T06:59:59Z"),
                           ("03-14T03:00:00-04:00", "03-14T07:00:00Z"),
                           ("11-07T01:30:00-04:00", "11-07T05:30:00Z"),
                           ("11-07T01:30:00-05:00", "11-07T06:30:00Z")):
            self.assertEqual(check("2027-" + local, "closed")["at_utc"], "2027-" + utc)

    def test_independent_core_books_and_early_close(self):
        for at, expected in (("2027-07-02T19:59:59Z", "open"), ("2027-11-25", "closed"),
                             ("2027-11-26T12:59:59.999999-05:00", "open"),
                             ("2027-11-26T13:00:00-05:00", "closed"),
                             ("2027-12-23T20:59:59Z", "open"), ("2027-12-31T20:59:59Z", "open")):
            check(at, expected)
            due = at[:10] + "T00:00:00Z"
            for etf, options in (("open", "closed"), ("closed", "open")):
                with self.subTest(at=at, etf=etf), self.assertRaises(ValueError):
                    calendar.audit(at, etf, options, due, due)

    def test_no_crypto_grace_on_any_day(self):
        for offset in range(365):
            day = date(2027, 1, 1) + timedelta(days=offset)
            state = "closed" if day.weekday() >= 5 or str(day)[5:] in REOPEN else "open"
            due = f"{day}T00:00:00Z"
            stale = f"{day - timedelta(days=1)}T00:00:00Z"
            check(str(day), state)
            for btc, eth in ((stale, due), (due, stale)):
                with self.subTest(day=day, btc=btc, eth=eth), self.assertRaises(ValueError):
                    calendar.audit(str(day), state, state, btc, eth)

    def test_crypto_rolls_at_utc_midnight_independently_of_et(self):
        check("2027-07-05T19:59:59.999999-04:00", "closed")
        at = "2027-07-05T20:00:00-04:00"
        self.assertEqual(check(at, "closed", "2027-07-06")["date_et"], "2027-07-05")
        with self.assertRaises(ValueError):
            check(at, "closed")
        for bad in ("", "2027-07-06T00:00:00", "2027-07-06T00:00:01Z", "2027-07-07T00:00:00Z"):
            with self.assertRaises(ValueError):
                calendar.audit(at, "closed", "closed", "2027-07-06T00:00:00Z", bad)
        self.assertEqual(check("2028-01-01T04:59:59Z", "closed")["date_et"], "2027-12-31")

    def test_invalid_days_naive_timestamps_and_offsets(self):
        for at in ("2027-02-29", "2027-04-31", "2027-1-1", "2026-12-31", "2028-01-01",
                   "2027-01-01T04:59:59Z", "2028-01-01T05:00:00Z", "2027-01-02T13:00:00",
                   "2027-01-02T00:00:00-00:00", "2027-01-02T14:00:00+01:60",
                   "2027-01-02T16:00:00.0000001Z", "2027-01-02T24:00:00Z",
                   "2027-01-02T16:00:00+24:00", "2027-01-02T15:60:00Z",
                   "2027-01-02T15:00:60Z"):
            with self.subTest(at=at), self.assertRaises(ValueError):
                check(at, "closed")
        # Valid next-day receipts must not mask normalization of hour 24.
        with self.assertRaises(ValueError):
            check("2027-01-02T24:00:00Z", "closed", "2027-01-03")

    def test_missing_or_fixed_offset_zone_refused_cleanly(self):
        for config in (dict(side_effect=calendar.ZoneInfoNotFoundError()), dict(return_value=timezone.utc)):
            with patch.object(calendar, "ZoneInfo", **config), redirect_stdout(io.StringIO()) as out, \
                    redirect_stderr(io.StringIO()) as err:
                self.assertEqual(calendar.main([]), 1)
                self.assertEqual(out.getvalue(), "")
                self.assertIn("America/New_York", err.getvalue())

    def test_isolated_cli_rehearsal_snapshot_and_refusals(self):
        def cli(*args):
            return subprocess.run([sys.executable, "-IS", str(SCRIPT), *args], env={},
                                  capture_output=True, timeout=10)

        result = cli()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(json.loads(result.stdout), dict(
            synthetic=True, tier3_locked=True, route="ROUTE_SHADOW_ONLY", scope="NYSE core session",
            year=2027, checks=1369, days={"regular": 250, "early-close": 1, "closed": 114}))
        due = "2027-11-25T00:00:00Z"
        args = ["2027-11-25", "closed", "closed", due, due]
        result = cli(*args)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(json.loads(result.stdout)["session"], "closed")
        for bad in (args[:-1], [*args[:-1], "2027-11-24T00:00:00Z"],
                    ["/tmp/SEALED-holdout-example/x", *args[1:]], [*args[:-1], "sealed-holdout-X"]):
            result = cli(*bad)
            self.assertEqual(result.returncode, 1)
            self.assertEqual(result.stdout, b"")
            self.assertNotIn(b"holdout", result.stderr)


if __name__ == "__main__":
    unittest.main()
