"""Invented weekly counts only. Calendar examples do not reproduce DOL data."""
from datetime import date, timedelta
import unittest
from unittest.mock import patch

from research.datalake import dol_claims_vintage as dol
from research.factory.ledger import encode

CUTOFF = "2025-09-11T00:00:00Z"


def release(saturday, stamp):
    def entry(day, count):
        return dict(week_ending=day.isoformat(), claims=count, vintage_utc=stamp,
                    release_kind="first_print")
    return dict(published_utc=stamp, initial=entry(saturday, 100),
                continuing=entry(saturday - timedelta(weeks=1), 800))


def fixture(n=16, first=date(2021, 8, 28)):
    rows = []
    for i in range(n):
        saturday = first + timedelta(weeks=i)
        stamp = (saturday + timedelta(days=5)).isoformat() + "T13:30:00Z"
        rows.append(release(saturday, stamp))
    return dict(schema="gelt.dol.claims.vintage.v1", evidence="SYNTHETIC",
                cutoff_utc=CUTOFF, holdout_materialized=False, releases=rows)


def stress():
    data = fixture(76)
    for index in (13, 39, 70):
        data["releases"][index]["initial"]["claims"] += 20
        data["releases"][index]["continuing"]["claims"] += 50
    return data


class DualVeto(unittest.TestCase):
    def test_three_synthetic_runs(self):
        data = stress()
        raw = encode(data)
        with patch("socket.socket", side_effect=AssertionError):
            report = dol.evaluate_json(raw)
            self.assertEqual(report, dol.evaluate(data))
        self.assertEqual(encode(data), raw)
        self.assertEqual(report["episode_releases_utc"], [
            "2021-12-09T13:30:00Z", "2022-06-09T13:30:00Z", "2023-01-12T13:30:00Z"])
        self.assertEqual(report["veto_episode_count"], 3)
        self.assertTrue(report["has_2022_episode"])
        self.assertEqual([i for i, r in enumerate(report["readings"]) if r["veto"]],
                         [14, 15, 16, 40, 41, 42, 71, 72, 73])
        self.assertTrue(report["tier3_locked"])
        self.assertFalse(report["holdout_materialized"])
        self.assertEqual(report["evidence"], "SYNTHETIC")
        self.assertEqual(report["status"], "NOT_QUALIFIED")

    def test_warmup_exact_tie_and_single_count_difference(self):
        data = fixture()
        for row in data["releases"]:
            for series in ("initial", "continuing"):
                row[series]["claims"] = 10**17
        data["releases"][12]["initial"]["claims"] += 1
        data["releases"][13]["continuing"]["claims"] += 1
        rows = dol.evaluate(data)["readings"]
        self.assertTrue(all(r["initial_above"] is None and r["continuing_above"] is None
                            and not r["veto"] for r in rows[:12]))
        self.assertIs(rows[12]["initial_above"], True)
        self.assertIs(rows[12]["continuing_above"], False)
        self.assertEqual([r["veto"] for r in rows[12:]], [False, False, True, True])

    def test_either_series_breaks_confirmation(self):
        for series in ("initial", "continuing"):
            data = fixture()
            rows = data["releases"]
            for key in ("initial", "continuing"):
                rows[12][key]["claims"] += 1
            rows[13][series]["claims"] -= 1  # exact tie on this release
            rows[14][series]["claims"] += 1
            result = dol.evaluate(data)["readings"]
            self.assertEqual([r[series + "_above"] for r in result[12:]], [True, False, True, True])
            self.assertEqual([r["veto"] for r in result[12:]], [False, False, False, True])

    def test_oldest_release_leaves_thirteen_release_window(self):
        data = fixture(14)
        for series in ("initial", "continuing"):
            data["releases"][0][series]["claims"] += 9
            data["releases"][12][series]["claims"] += 4
        # 13 * 4 == 4 * (9 + 4). The oldest count rolls off one release later.
        rows = dol.evaluate(data)["readings"]
        self.assertEqual([r["initial_above"] for r in rows[-2:]], [False, True])
        self.assertFalse(rows[-1]["veto"])

    def test_publication_exclusive_and_prefix_stable(self):
        data = stress()
        tie = dol.evaluate(data, as_of_utc="2022-06-09T13:30:00Z")
        self.assertEqual(tie["veto_episode_count"], 1)
        self.assertFalse(tie["has_2022_episode"])
        after = dol.evaluate(data, as_of_utc="2022-06-09T13:30:00.000001Z")
        self.assertEqual(after["veto_episode_count"], 2)
        self.assertEqual(after["readings"][:-1], tie["readings"])
        data["releases"][40]["continuing"]["claims"] = 0
        self.assertEqual(dol.evaluate(data, as_of_utc="2022-06-09T13:30:00Z"), tie)
        self.assertEqual(dol.evaluate(data, as_of_utc="2021-09-02T13:30:00Z")["readings"], [])

    def test_holiday_publication_confirms_on_wednesday(self):
        data = fixture(14, first=date(2024, 8, 24))
        rows = data["releases"]
        self.assertEqual(rows[12]["published_utc"], "2024-11-21T13:30:00Z")
        rows[13] = release(date(2024, 11, 23), "2024-11-27T13:30:00Z")
        self.assertEqual(rows[13]["continuing"]["week_ending"], "2024-11-16")
        for series in ("initial", "continuing"):
            rows[12][series]["claims"] += 1
        self.assertEqual(dol.evaluate(data)["episode_releases_utc"], ["2024-11-27T13:30:00Z"])


class InvalidVintage(unittest.TestCase):
    def reject_hidden(self, data):
        with self.assertRaises(ValueError):
            dol.evaluate(data, as_of_utc="2021-01-01T00:00:00Z")

    def test_revisions_never_replace_first_prints(self):
        for series in ("initial", "continuing"):
            for change in (dict(release_kind="revised"), dict(release_kind="retrospective"),
                           dict(vintage_utc="2022-04-07T12:30:00Z"), dict(revised_claims=45)):
                data = fixture(2, first=date(2022, 3, 26))
                rows = data["releases"]
                rows[0] = release(date(2022, 3, 26), "2022-03-31T12:30:00Z")
                rows[1] = release(date(2022, 4, 2), "2022-04-07T12:30:00Z")
                dol.evaluate(data)
                rows[0][series].update(change)
                with self.subTest(series=series, change=change):
                    self.reject_hidden(data)

    def test_gap_duplicate_or_reordered_publications(self):
        for change in ("gap", "duplicate", "reissued", "reversed", "same_time"):
            data = stress()
            rows = data["releases"]
            if change == "gap":
                del rows[14]
            elif change == "duplicate":
                rows.insert(14, rows[13])
            elif change == "reissued":
                rows.insert(14, release(date(2021, 11, 27), "2021-12-02T14:00:00Z"))
            elif change == "reversed":
                rows[13], rows[14] = rows[14], rows[13]
            else:
                rows[14] = release(date(2021, 12, 4), rows[13]["published_utc"])
            with self.subTest(change=change):
                self.reject_hidden(data)

    def test_bad_dates_timestamps_and_cutoff(self):
        for stamp in (None, "", "2021-09-02", "2021-09-02T12:30:00+00:00",
                      "2021-09-02T12:30:00.0000001Z", "2021-08-28T12:30:00Z",
                      "2021-09-04T12:30:00Z", CUTOFF, "2025-09-12T00:00:00Z"):
            data = fixture(1)
            data["releases"][0] = release(date(2021, 8, 28), stamp)
            with self.subTest(stamp=stamp):
                self.reject_hidden(data)
        for series in ("initial", "continuing"):
            for field, value in (("week_ending", "2025-09-11"), ("week_ending", "2021-08-27"),
                                 ("week_ending", "2021-08-14"), ("vintage_utc", CUTOFF)):
                data = fixture(1)
                data["releases"][0][series][field] = value
                self.reject_hidden(data)
        for stamp in (CUTOFF, "2026-01-01T00:00:00Z", "2021-09-02"):
            with self.assertRaises(ValueError):
                dol.evaluate(fixture(), as_of_utc=stamp)
        data = fixture(1)
        data["releases"][0] = release(date(2025, 9, 6), "2025-09-10T23:59:59.999999Z")
        self.assertEqual(len(dol.evaluate(data)["readings"]), 1)
        data["releases"][0] = release(date(2025, 9, 6), CUTOFF)
        self.reject_hidden(data)

    def test_exact_schema_counts_and_duplicate_json_keys(self):
        for change in (dict(holdout_materialized=0), dict(holdout_materialized=True),
                       dict(schema="other"), dict(evidence="historical"), dict(releases=[]),
                       dict(cutoff_utc="2025-09-12T00:00:00Z"), dict(extra=True)):
            self.reject_hidden(dict(fixture(), **change))
        for field in fixture(1)["releases"][0]:
            data = fixture(1)
            del data["releases"][0][field]
            self.reject_hidden(data)
        for series in ("initial", "continuing"):
            for field in fixture(1)["releases"][0][series]:
                data = fixture(1)
                del data["releases"][0][series][field]
                self.reject_hidden(data)
            for count in (None, "100", -1, 10**18, 1.0, True):
                data = fixture(1)
                data["releases"][0][series]["claims"] = count
                self.reject_hidden(data)
        raw = encode(fixture(1))
        for bad in (b'"claims":99,"claims":100', b'"claims":100.0', b'"claims":NaN'):
            with self.assertRaises(ValueError):
                dol.evaluate_json(raw.replace(b'"claims":100', bad))


if __name__ == "__main__":
    unittest.main()
