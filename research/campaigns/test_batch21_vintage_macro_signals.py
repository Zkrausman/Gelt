"""Batch 21 uses invented values only. No private files, provider clients or market inputs."""
from datetime import date, datetime, timedelta
from fractions import Fraction as F
import json
from pathlib import Path
import subprocess
import sys
import unittest
from unittest.mock import patch

from research.campaigns import batch21_vintage_macro_signals as bench
from research.datalake import vintage_alfred_cpi as cpi
from research.datalake import vintage_cftc as cftc


def report(period, released, long, short=10, oi=100):
    return dict(market="BTC", trader_class="leveraged_money", release_kind="initial",
                report_date=period, published_utc=released,
                long=long, short=short, open_interest=oi)


def weekly():
    return [report("2023-02-21", "2023-02-24T20:30:00Z", 50),
            report("2023-02-28", "2023-03-03T20:30:00Z", 20),
            report("2023-03-07", "2023-03-09T20:30:00Z", 40)]


def print_row(period, released, value, kind="initial"):
    return dict(series_id="CPIAUCNS", date=period+"-01", realtime_start=released,
                value=value, release_kind=kind)


def monthly():
    # Four anchor months, including a year boundary. 4% now against 3% earlier.
    return [print_row("2021-11", "2021-12-10", "100"),
            print_row("2022-11", "2022-12-10", "103"),
            print_row("2022-02", "2022-03-10", "100"),
            print_row("2023-02", "2023-03-09", "104")]


def bundle():
    return dict(cutoff_utc="2025-09-11T00:00:00Z", holdout_materialized=False,
                cftc=[dict(r, contract_code="133741", contract_size_btc="5") for r in weekly()],
                cpi=monthly(),
                btc_opens=[dict(open_utc=f"2023-03-{i:02d}T00:00:00Z", BTC=p)
                           for i, p in zip((9, 10, 11, 12), ("90", "100", "95", "110"))],
                etf_opens=[dict(open_utc="2023-03-09T14:30:00Z", GLD="90", XLE="60"),
                           dict(open_utc="2023-03-10T14:30:00Z", GLD="100", XLE="50"),
                           dict(open_utc="2023-03-13T13:30:00Z", GLD="120", XLE="45")])


def three_quarters():
    data = bundle()
    data["btc_opens"] = []
    data["etf_opens"] = []
    # A fresh signal at the June 30 scheduled open would carry across July 1.
    for r in (report("2023-06-20", "2023-06-23T20:30:00Z", 20),
              report("2023-06-27", "2023-06-29T20:30:00Z", 40)):
        data["cftc"].append(dict(r, contract_code="133741", contract_size_btc="5"))
    day = date(2023, 3, 9)
    while day <= date(2023, 7, 14):
        price = "100" if day <= date(2023, 3, 10) else "110"
        data["btc_opens"].append(dict(open_utc=f"{day}T00:00:00Z", BTC=price))
        if day.weekday() < 5:
            data["etf_opens"].append(dict(open_utc=f"{day}T13:30:00Z", GLD=price, XLE=price))
        day += timedelta(days=1)
    return data


class Releases(unittest.TestCase):
    def test_actual_publication_and_strict_boundary(self):
        rows = weekly()
        t = cftc.utc(rows[-1]["published_utc"])
        series = cftc.parse(reversed(rows))
        self.assertEqual(series.delta(t), F(-3, 10))
        self.assertEqual(series.delta(t+timedelta(microseconds=1)), F(1, 5))
        rows[-1].update(long="1", short="2", open_interest="3")
        self.assertEqual(cftc.parse(rows).delta(t+timedelta(hours=1)), F(-1, 3)-F(1, 10))

    def test_delayed_release_cannot_open_retroactively(self):
        before = bundle()
        after = bundle()
        after["cftc"][-1]["published_utc"] = "2023-03-10T00:00:00.000001Z"
        self.assertEqual(bench.evaluate(before)["btc"]["trips"], 1)
        self.assertEqual(bench.evaluate(after)["btc"]["trades"], [])
        # A later positive delta cannot generate a mid-cycle entry.
        _, positions, _, _ = bench.validated(after)
        self.assertGreater(positions.delta(cftc.utc("2023-03-11T00:00:00Z")), 0)

    def test_missing_week_or_stale_pair(self):
        rows = weekly()
        t = cftc.utc("2023-03-10T00:00:00Z")
        for partial in ([], rows[-1:], [rows[0], rows[2]]):
            self.assertIsNone(cftc.parse(partial).delta(t))
        self.assertIsNone(cftc.parse(rows).delta(t+timedelta(days=11)))
        rows[-1]["published_utc"] = "2023-03-15T00:00:00Z"
        self.assertIsNone(cftc.parse(rows).delta(t+timedelta(days=6)))

    def test_invalid_release_evidence(self):
        row = weekly()[0]
        for key, values in {
            "market": ["ETH", ""], "trader_class": ["dealers"], "release_kind": ["revision"],
            "report_date": ["2023-02-24", "2023-02-30", "20230221"],
            "published_utc": ["", None, "2023-02-24", "2023-02-24T20:30:00",
                              "2023-02-24T20:30:00-05:00", "2023-02-24T20:30:00.0000001Z",
                              "2025-09-11T00:00:00Z"],
            "long": [-1, True, "101", "1.5"], "short": [101], "open_interest": [0, "NaN"],
        }.items():
            for bad in values:
                with self.subTest(key=key, bad=bad), self.assertRaises(ValueError):
                    cftc.parse([dict(row, **{key: bad})])
        for bad in ([row, row], [row, dict(row, report_date="2023-02-20")],
                    [row, dict(row, published_utc="2023-02-25T03:00:00Z")],
                    [{k: v for k, v in row.items() if k != "published_utc"}]):
            with self.assertRaises(ValueError):
                cftc.parse(bad)

    def test_release_date_is_not_preopen_evidence(self):
        rows = monthly()
        vintages = cpi.parse(reversed(rows))
        self.assertIsNone(vintages.as_of(cftc.utc("2023-03-09T23:59:59Z")))
        next_open = cftc.utc("2023-03-10T14:30:00Z")
        actual = vintages.as_of(next_open)
        self.assertEqual((actual.yoy, actual.prior_yoy, actual.inflation_gate), (F(4, 100), F(3, 100), True))
        for value, prior in (("103.9999999999999999", "103"), ("104", "104"), ("104", "105")):
            rows[-1]["value"] = value
            rows[1]["value"] = prior
            self.assertFalse(cpi.parse(rows).as_of(next_open).inflation_gate)

    def test_revisions_cannot_backfill_or_refresh_first_prints(self):
        rows = monthly()
        revision = print_row("2022-02", "2023-03-10", "200", "revision")
        later = print_row("2023-02", "2023-04-22", "99", "revision")
        with_revisions = cpi.parse([later, revision]+rows)
        for stamp in ("2023-03-10T14:30:00Z", "2023-03-13T13:30:00Z"):
            at = cftc.utc(stamp)
            self.assertEqual(with_revisions.as_of(at), cpi.parse(rows).as_of(at))
            self.assertTrue(with_revisions.as_of(at).inflation_gate)
        self.assertIsNone(with_revisions.as_of(cftc.utc("2023-04-24T13:30:00Z")))
        for i in range(4):
            self.assertIsNone(cpi.parse(rows[:i]+rows[i+1:]+[revision]).as_of(at))
        changed = bundle()
        changed["cpi"].append(revision)
        self.assertEqual(bench.evaluate(changed), bench.evaluate(bundle()))

    def test_invalid_vintages_and_clocks(self):
        row = monthly()[-1]
        for key, changes in {
            "series_id": ["other"], "release_kind": ["", "latest"],
            "date": ["2023-02-15", "2023-03-01"],
            "realtime_start": [None, "2023-02-28", "2023-03-09T00:00:00Z", "2025-09-11"],
            "value": [0, 104, True, "1e2", ".", "-1", "0", "1/2"],
        }.items():
            for value in changes:
                with self.subTest(key=key, value=value), self.assertRaises(ValueError):
                    cpi.parse([dict(row, **{key: value})])
        for bad in ([row, row], [row, dict(row, realtime_start="2023-03-10")],
                    [row, print_row("2023-02", "2023-03-01", "102", "revision")],
                    [{k: v for k, v in row.items() if k != "realtime_start"}]):
            with self.assertRaises(ValueError):
                cpi.parse(bad)
        for method in (cpi.parse([]).as_of, cftc.parse([]).delta):
            for invalid in (cftc.CUTOFF, datetime(2023, 3, 10), "2023-03-10"):
                with self.assertRaises(ValueError):
                    method(invalid)


class Harness(unittest.TestCase):
    def test_identity_and_boundary_before_share_calculation(self):
        for change in (dict(contract_code="133742", contract_size_btc="0.1"),
                       dict(contract_code=133741), dict(contract_code="133742"),
                       dict(contract_size_btc="0.1"), dict(contract_size_btc=5), dict(market="MBT")):
            data = three_quarters()
            data["cftc"][-1].update(change)
            for stress in (False, True):
                with patch.object(cftc, "parse") as parse, self.assertRaisesRegex(ValueError, "standard"):
                    bench.evaluate(data, stress=stress)
                parse.assert_not_called()
        for key in ("contract_code", "contract_size_btc"):
            data = bundle()
            del data["cftc"][0][key]
            with self.assertRaises(ValueError):
                bench.evaluate(data)
        for change in (dict(cutoff_utc="2025-09-11"), dict(cutoff_utc="2025-09-12T00:00:00Z"),
                       dict(holdout_materialized=True), dict(holdout_materialized=0)):
            with self.assertRaises(ValueError):
                bench.evaluate(dict(bundle(), **change))
        for key in ("cutoff_utc", "holdout_materialized"):
            data = bundle()
            del data[key]
            with self.assertRaises(ValueError):
                bench.evaluate(data)

    def test_quarter_stress_and_exact_costs(self):
        data = three_quarters()
        with patch("socket.socket", side_effect=AssertionError("network")):
            report = bench.evaluate(data, stress=True)
            self.assertEqual(report, bench.evaluate(three_quarters(), stress=True))
        self.assertIs(report["holdout_materialized"], False)
        self.assertEqual(report["cutoff_utc"], "2025-09-11T00:00:00Z")
        self.assertTrue(report["tier3_locked"])
        self.assertEqual(report["status"], "NOT_QUALIFIED")
        folds = report["leave_one_quarter_out"]
        self.assertEqual(list(folds), ["2023-Q1", "2023-Q2", "2023-Q3"])
        self.assertEqual(list(report["full"]), ["1x", "2x", "3x"])
        baseline = bench.evaluate(data)
        for sleeve in ("btc", "etf"):
            self.assertEqual(report["full"]["2x"][sleeve], baseline[sleeve])
        for m in (1, 2, 3):
            tier = f"{m}x"
            self.assertEqual(report["full"][tier]["btc"]["trips"], 2)
            self.assertEqual(folds["2023-Q1"][tier]["etf"][0]["trips"], 0)
            self.assertEqual(folds["2023-Q1"][tier]["btc"]["trips"], 1)
            for q in ("2023-Q2", "2023-Q3"):
                case = folds[q][tier]
                self.assertEqual(case["btc"]["side_bp"], 25*m)
                self.assertEqual([x["side_bp"] for x in case["etf"]], [5*m, 10*m, 15*m])
                for book in [case["btc"], *case["etf"]]:
                    self.assertEqual(book["trips"], 1)
                    rate = F(book["side_bp"], 10000)
                    self.assertEqual(F(book["net_return"]), F(11, 10)*(1-rate)/(1+rate)-1)
                    self.assertGreater(F(book["fees_usd"]), 0)
            self.assertTrue(folds["2023-Q2"][tier]["etf"][0]["trades"][-1]["at"].startswith("2023-03-31"))
        # Changing excluded prices and releases cannot affect the retained path.
        for row in data["btc_opens"]:
            if "2023-04" <= row["open_utc"] < "2023-07":
                row["BTC"] = "999"
        data["cftc"][-1]["long"] = 0
        changed = bench.evaluate(data, stress=True)
        self.assertEqual(folds["2023-Q2"], changed["leave_one_quarter_out"]["2023-Q2"])
        self.assertNotEqual(report["full"], changed["full"])

    def test_stress_requires_coverage_and_validates_before_omission(self):
        with self.assertRaisesRegex(ValueError, "coverage"):
            bench.evaluate(bundle(), stress=True)
        data = three_quarters()
        data["etf_opens"] = data["etf_opens"][:3]
        with self.assertRaisesRegex(ValueError, "coverage"):
            bench.evaluate(data, stress=True)
        data = three_quarters()
        data["cftc"][-1]["published_utc"] = "2025-09-11T00:00:00Z"
        with self.assertRaisesRegex(ValueError, "cutoff"):
            bench.evaluate(data, stress=True)

    def test_exact_round_trips_and_conservation(self):
        with patch("socket.socket", side_effect=AssertionError("network")):
            result = bench.evaluate(bundle())
        for case, gain in [(result["btc"], F(11, 10))]+[(r, F(21, 20)) for r in result["etf"]]:
            self.assertEqual(case["trips"], 1)
            buy, sell = case["trades"]
            rate = F(case["side_bp"], 10000)
            self.assertEqual(F(buy["gross_usd"])+F(buy["fee_usd"]), 225)
            self.assertEqual(F(buy["cash_usd"]), 0)
            self.assertEqual(F(sell["gross_usd"]), gain*F(buy["gross_usd"]))
            self.assertEqual(F(case["final_usd"])+F(case["fees_usd"]),
                             225+F(sell["gross_usd"])-F(buy["gross_usd"]))
            self.assertEqual(F(case["net_return"]), gain*(1-rate)/(1+rate)-1)
            self.assertTrue(buy["at"].startswith("2023-03-10"))
        self.assertEqual([r["side_bp"] for r in result["etf"]], [10, 20, 30])

    def test_missing_evidence_is_cash_and_staleness_exits(self):
        b = bundle()
        b.update(cpi=[], cftc=[])
        result = bench.evaluate(b)
        for case in [result["btc"], *result["etf"]]:
            self.assertEqual((case["trades"], case["final_usd"], case["fees_usd"]), ([], "225", "0"))
        records = [bench.Open(cftc.utc(f"2023-03-{i:02d}T00:00:00Z"), (F(1),)) for i in range(10, 23)]
        targets = bench.exposure(records, cftc.parse(weekly()), bench.BTC)
        self.assertEqual(targets, [True]*10+[False]*3)
        stamps = ["2023-04-21T13:30:00Z", "2023-04-24T13:30:00Z"]
        etfs = [bench.Open(cftc.utc(s), (F(1), F(1))) for s in stamps]
        self.assertEqual(bench.exposure(etfs, cpi.parse(monthly()), bench.ETF), [True, False])

    def test_fee_inclusive_floors_and_rolling_turnover(self):
        for symbols, fee, price in ((bench.BTC, 50, 60), (bench.ETF, 30, 89)):
            rows = [bench.Open(cftc.utc("2023-01-01T00:00:00Z")+timedelta(days=i),
                               (F(p),)*len(symbols)) for i, p in enumerate((100, price, 100, 100))]
            case = bench.simulate(rows, [True, False, True, False], symbols, fee)
            self.assertEqual(case["trips"], 1)
            self.assertEqual(case["blocked_opens"], 1)
        days = [date(2023, 1, 1)+timedelta(days=i) for i in range(730)]
        picks = [d for d in days if bench.scheduled(d)]
        self.assertTrue(all(d.weekday() == 4 for d in picks))
        self.assertEqual({(z-a).days for a, z in zip(picks, picks[1:])}, {14})
        self.assertEqual(max(sum(d <= x < d+bench.YEAR for x in picks) for d in days), 27)
        for symbols, limit in ((bench.BTC, 30), (bench.ETF, 60)):
            rows = [bench.Open(cftc.utc(d.isoformat()+"T00:00:00Z"), (F(1),)*len(symbols)) for d in days]
            result = bench.simulate(rows, [True, False]*365, symbols, 1)
            self.assertEqual(result["max_turnover_365d"], limit)
            self.assertGreater(result["blocked_opens"], 0)
            self.assertEqual(result["trades"][-1]["action"], "exit")

    def test_cutoff_order_and_malformed_open(self):
        for key in ("btc_opens", "etf_opens"):
            for bad in ("2025-09-11T00:00:00Z", "2025-09-11T13:30:00Z", "2023-03-09", None):
                b = bundle()
                b[key][-1]["open_utc"] = bad
                with self.assertRaises(ValueError):
                    bench.evaluate(b)
            b = bundle()
            b[key].reverse()
            with self.assertRaises(ValueError):
                bench.evaluate(b)
        for price in (0, "0", "NaN", "1e2", "1/2"):
            b = bundle()
            b["btc_opens"][0]["BTC"] = price
            with self.assertRaises(ValueError):
                bench.evaluate(b)

    def test_fee_hurdles_are_exact(self):
        for side, target in ((50, 150), (50, 0), (10, 0), (20, 0), (30, 0)):
            gross = bench.gross_bps(side, target)
            self.assertEqual((10000+gross)*(10000-side)/(10000+side)-10000, target)
        self.assertTrue(252 < bench.gross_bps(50, 150) < 253)
        self.assertEqual(bench.gross_bps(30), F(60000, 997))

    def test_cli_reports_and_stdin(self):
        def cli(*args, data=b"", success=True):
            p = subprocess.run([sys.executable, "-B", "-m", bench.__name__, *args], input=data,
                               capture_output=True, check=False)
            if success:
                self.assertEqual(p.returncode, 0, p.stderr)
            else:
                self.assertNotEqual(p.returncode, 0)
                self.assertEqual(p.stdout, b"")
                self.assertIn(b"NOT_SCORED", p.stderr)
            return p.stdout

        path = Path(__file__).resolve().parents[2]/"docs/research/batch21-vintage-macro-readiness"
        raw = cli()
        self.assertEqual(raw, path.with_suffix(".json").read_bytes())
        self.assertEqual(cli("--markdown"), path.with_suffix(".md").read_bytes())
        report = json.loads(raw)
        self.assertEqual((report["status"], report["readiness"], report["historical_results"]),
                         ("NOT_QUALIFIED", "AWAITING_POINT_IN_TIME_DATA", None))
        self.assertTrue(report["tier3_locked"])
        self.assertEqual(report["route"], "ROUTE_SHADOW_ONLY")
        data = json.dumps(bundle()).encode()
        self.assertEqual(json.loads(cli("--stdin", data=data)), bench.evaluate(bundle()))
        for bad in (b'{"cpi":[],"cpi":[]}', b'{"x":1.5}', b'{"x":NaN}', b"{}",
                    data.replace(b"2023-03-09T20:30:00Z", b"2025-09-11T00:00:00Z")):
            cli("--stdin", data=bad, success=False)
        cli("--stress-stdin", data=data, success=False)
        multi = three_quarters()
        self.assertEqual(json.loads(cli("--stress-stdin", data=json.dumps(multi).encode())),
                         bench.evaluate(multi, stress=True))
        cli("--input", success=False)
        with self.assertRaises(PermissionError):
            bench.offline("socket.connect", ())
