"""Boundary controls for the offline fleet rehearsal."""
from datetime import date, datetime, timedelta, timezone
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

from ops.fleet import holiday_boundary_check as holiday


class HolidayBoundary(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name).resolve()
        self.path = self.root/"etf.forward.json"
        holiday.publish_etf(self.path, holiday.LAST)
        self.options = holiday.publish_options(self.root, holiday.LAST)

    def test_five_days_and_independent_deadlines(self):
        report = holiday.replay()
        self.assertIs(report["tier3_locked"], True)
        self.assertEqual(report["route"], "ROUTE_SHADOW_ONLY")
        rows = report["checks"]
        self.assertEqual([row["at"][:10] for row in rows[:5]],
                         ["2026-12-31", "2027-01-01", "2027-01-02", "2027-01-03", "2027-01-04"])
        self.assertTrue(all(row["crypto"] for row in rows))
        self.assertTrue(all(row["etf"] == "current" and row["options"] for row in rows[:7]))
        self.assertEqual([(row["at"][11:19], row["etf"], row["options"]) for row in rows[7:]], [
            ("21:15:00", "current", False), ("22:04:59", "current", False),
            ("22:05:00", "stale", False), ("22:05:00", "stale", True), ("22:05:00", "current", True)])
        cli = subprocess.run([sys.executable, "-IS", holiday.__file__], cwd=self.root, env={},
                             capture_output=True, check=True)
        self.assertEqual(json.loads(cli.stdout), report)
        self.assertEqual(cli.stderr, b"")

    def test_closure_at_each_publication_time(self):
        for day in range(1, 4):
            for hour, minute in ((14, 30), (21, 15), (22, 5), (23, 59)):
                now = datetime(2027, 1, day, hour, minute, tzinfo=timezone.utc)
                with self.subTest(at=now):
                    self.assertEqual(holiday.clocks(self.root, self.options, holiday.receipts(now.date()), now),
                                     dict(etf="current", options=True, crypto=True))

    def test_no_holiday_grace_for_either_crypto_book(self):
        for day in range(1, 5):
            now = datetime(2027, 1, day, tzinfo=timezone.utc)
            previous = holiday.receipts(now.date()-timedelta(days=1))
            daily = holiday.receipts(now.date())
            for i in range(2):
                with self.subTest(day=day, book=daily[i]["strategy_id"]):
                    mixed = daily.copy()
                    mixed[i] = previous[i]
                    self.assertEqual(holiday.clocks(self.root, self.options, mixed, now),
                                     dict(etf="current", options=True, crypto=False))
            self.assertTrue(holiday.clocks(self.root, self.options, previous+daily, now)["crypto"])

    def test_retouch_cannot_hide_a_missed_session(self):
        for now, prior in ((datetime(2027, 1, 2, 12, tzinfo=timezone.utc), date(2026, 12, 30)),
                           (datetime(2027, 1, 4, 22, 5, tzinfo=timezone.utc), holiday.LAST)):
            holiday.publish_etf(self.path, prior)
            options = holiday.publish_options(self.root, prior)
            for path in [self.path, *(self.root/"options-snapshots").iterdir()]:
                os.utime(path, (now.timestamp(),)*2)
            self.assertEqual(holiday.clocks(self.root, options, holiday.receipts(now.date()), now),
                             dict(etf="stale", options=False, crypto=True))

    def test_future_and_closed_day_publications_do_not_count(self):
        now = datetime(2027, 1, 3, 23, tzinfo=timezone.utc)
        holiday.publish_etf(self.path, holiday.REOPEN)
        for day in (date(2027, 1, 1), holiday.REOPEN):
            options = holiday.publish_options(self.root, day)
            self.assertEqual(holiday.clocks(self.root, options, holiday.receipts(now.date()), now),
                             dict(etf="invalid", options=False, crypto=True))
