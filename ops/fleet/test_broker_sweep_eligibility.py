"""Exercise the offline sweep CLI using only temporary synthetic schedules."""
import json
import os
from pathlib import Path
import runpy
import subprocess
import sys
import tempfile
import unittest

SCRIPT = Path(__file__).resolve().with_name("broker_sweep_eligibility.py")
report_from_json = runpy.run_path(str(SCRIPT))["report"]


def schedule(name="Example", fee="5", tiers=(("0", "4.25"),)):
    return dict(name=name, monthly_fee_usd=fee, fdic_eligible=True, posting_cadence="monthly",
                tiers=[dict(min_balance_usd=m, apy_pct=p) for m, p in tiers])


def fixture(*brokers):
    return dict(tier3_locked=True, as_of_date="2024-02-29", source_note="Synthetic example",
                brokers=list(brokers) or [schedule()])


class SweepTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.folder = Path(tmp.name)
        self.path = self.folder / "terms.json"

    def cli(self, path, *, cwd=None, refused=False):
        result = subprocess.run([sys.executable, "-IS", SCRIPT, path], capture_output=True,
                                stdin=subprocess.DEVNULL, cwd=cwd or self.folder, env={}, timeout=5)
        if refused:
            self.assertEqual(result.returncode, 2, result.stderr)
            self.assertEqual(result.stdout, b"")
            self.assertIn(b"invalid or unsafe sweep fixture", result.stderr)
        else:
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(result.stderr, b"")
        return result.stdout

    def compare(self, *brokers):
        self.path.write_text(json.dumps(fixture(*brokers)), encoding="utf-8")
        return json.loads(self.cli(self.path))

    def reject(self, doc):
        with self.assertRaises(ValueError):
            report_from_json(json.dumps(doc))

    def test_subscription_and_batch53(self):
        report = self.compare(schedule(), schedule("No fee", "0"))
        self.assertIs(report["tier3_locked"], True)
        self.assertEqual(report["as_of_date"], "2024-02-29")
        self.assertEqual(report["source_note"], "Synthetic example")
        self.assertEqual(report["baseline"], dict(ticket="FLEET-929", hypothetical=True,
                                                 apy_pct="4.25", monthly_fee_usd="0.00",
                                                 posting_cadence="monthly"))
        paid, free = report["brokers"]
        self.assertEqual(paid["annual_fee_usd"], "60.00")
        self.assertEqual(paid["fee_breakeven_balance_usd"], "1411.77")
        for row, control, expected in zip(paid["balances"], free["balances"], [
            ("500.00", "21.25", "-38.75", "-7.75", "-12.00"),
            ("1000.00", "42.50", "-17.50", "-1.75", "-6.00"),
            ("2500.00", "106.25", "46.25", "1.85", "-2.40"),
        ], strict=True):
            balance, gross, net, effective, delta = expected
            self.assertEqual(row, dict(balance_usd=balance, eligible=True, applied_apy_pct="4.25",
                                       gross_annual_yield_usd=gross, net_annual_yield_usd=net,
                                       effective_net_apy_pct=effective, baseline_annual_yield_usd=gross,
                                       delta_vs_baseline_usd="-60.00", delta_vs_baseline_pp=delta))
            self.assertEqual(control["net_annual_yield_usd"], gross)
            self.assertEqual(control["delta_vs_baseline_pp"], "0.00")

    def test_free_whole_balance_tiers_and_cliff(self):
        broker = schedule(fee=0, tiers=((501, 2), ("1000", "3.5"), ("2500.00", "4.25")))
        broker.update(fdic_eligible=False, posting_cadence="daily")
        result = self.compare(broker)["brokers"][0]
        self.assertIs(result["fdic_eligible"], False)
        self.assertEqual(result["posting_cadence"], "daily")
        self.assertEqual(result["fee_breakeven_balance_usd"], "501.00")
        self.assertEqual([(r["eligible"], r["effective_net_apy_pct"], r["net_annual_yield_usd"])
                          for r in result["balances"]],
                         [(False, "0.00", "0.00"), (True, "3.50", "35.00"), (True, "4.25", "106.25")])

    def test_fee_still_due_below_minimum(self):
        broker = schedule(fee="1", tiers=(("1000", "5"),))
        result = self.compare(broker)["brokers"][0]
        self.assertEqual(result["fee_breakeven_balance_usd"], "1000.00")
        low, exact, high = result["balances"]
        self.assertIs(low["eligible"], False)
        self.assertEqual(low["applied_apy_pct"], "0.00")
        self.assertEqual(low["net_annual_yield_usd"], "-12.00")
        self.assertEqual(low["effective_net_apy_pct"], "-2.40")
        self.assertEqual(exact["net_annual_yield_usd"], "38.00")
        self.assertEqual(high["net_annual_yield_usd"], "113.00")

    def test_first_feasible_cent_in_its_actual_tier(self):
        cases = [
            ("0", ((0, 0),), "0.00"),
            ("1", ((0, 0),), None),
            ("1", ((0, 3),), "400.00"),
            ("1", ((0, 3), (400, 0)), None),
            ("1", ((0, 3), ("400.01", 0)), "400.00"),
            ("1", ((0, 1), (500, 4)), "500.00"),
            ("1", ((0, 0), (500, 1)), "1200.00"),
            ("1", ((0, "2.999999999999999999"),), "400.01"),
        ]
        brokers = [schedule(str(i), fee, tiers) for i, (fee, tiers, _) in enumerate(cases)]
        results = self.compare(*brokers)["brokers"]
        self.assertEqual([r["fee_breakeven_balance_usd"] for r in results], [c[2] for c in cases])

    def test_exact_numeric_input_and_reproducible_bytes(self):
        raw = json.dumps(fixture(schedule(fee=0))).replace('"4.25"', '4.250000000000000001')
        self.path.write_text(raw, encoding="utf-8")
        first = self.cli(self.path.name)
        self.assertEqual(self.cli(self.path), first)
        row = json.loads(first)["brokers"][0]["balances"][0]
        self.assertEqual(row["gross_annual_yield_usd"], "21.250000000000000005")
        self.assertEqual(row["delta_vs_baseline_usd"], "0.000000000000000005")
        self.assertEqual(row["delta_vs_baseline_pp"], "0.000000000000000001")

    def test_required_fields_and_lock(self):
        for changes in (dict(tier3_locked=False), dict(tier3_locked=1), dict(tier3_locked="true"),
                        dict(as_of_date="2025-02-29"), dict(as_of_date="20240229"),
                        dict(source_note="  "), dict(brokers=[]), dict(brokers=[schedule()] * 2),
                        dict(brokers=[schedule(), None]), dict(live=True)):
            with self.subTest(changes=changes):
                self.reject(dict(fixture(), **changes))
        doc = fixture()
        broker = doc["brokers"][0]
        for obj in (doc, broker, broker["tiers"][0]):
            for key in list(obj):
                with self.subTest(missing=key):
                    value = obj.pop(key)
                    self.reject(doc)
                    obj[key] = value

    def test_no_partial_report_on_refusal(self):
        for doc in (dict(fixture(), tier3_locked=False), fixture(schedule(), schedule("Bad", "-1"))):
            self.path.write_text(json.dumps(doc), encoding="utf-8")
            self.cli(self.path, refused=True)

    def test_invalid_schedules(self):
        for changes in (dict(name=""), dict(fdic_eligible=1), dict(fdic_eligible="false"),
                        dict(posting_cadence="sometimes"), dict(tiers=[]), dict(tiers={}),
                        dict(monthly_fee_usd="0.001"), dict(tier3_locked=False)):
            with self.subTest(changes=changes):
                self.reject(fixture(dict(schedule(), **changes)))
        for tiers in (((1, 3), (0, 4)), ((1, 2), ("1.00", 3)), (("0.001", 2),)):
            with self.subTest(tiers=tiers):
                self.reject(fixture(schedule(tiers=tiers)))

    def test_invalid_amounts(self):
        for key in ("monthly_fee_usd", "min_balance_usd", "apy_pct"):
            for value in (-1, "-0.01", True, None, [], "NaN", "1e2", "0." + "1" * 19):
                with self.subTest(key=key, value=value):
                    broker = schedule()
                    target = broker if key == "monthly_fee_usd" else broker["tiers"][0]
                    target[key] = value
                    self.reject(fixture(broker))

    def test_strict_json(self):
        raw = json.dumps(fixture()).encode()
        for bad in (b"", b"\xff", raw + b"{}", b'{"tier3_locked":false,' + raw[1:],
                    raw.replace(b'"4.25"', b'1, "apy_pct":2'), raw.replace(b'"4.25"', b'NaN'),
                    raw.replace(b'"4.25"', b'1e999'), raw + b" " * (1 << 20)):
            with self.subTest(length=len(bad)):
                self.path.write_bytes(bad)
                self.cli(self.path, refused=True)

    def test_refuse_holdout_and_nonlocal_paths(self):
        sealed = self.folder / "SeAlEd-Holdout-example"
        sealed.mkdir()
        nested = sealed / "terms.json"
        marked = self.folder / "example-sealed-holdout-test.json"
        for path in (nested, marked, self.path):
            path.write_text(json.dumps(fixture()), encoding="utf-8")
        alias = self.folder / "alias"
        alias.symlink_to(sealed, target_is_directory=True)
        link = self.folder / "linked.json"
        link.symlink_to(nested)
        fifo = self.folder / "pipe"
        os.mkfifo(fifo)
        for path in (nested, marked, alias / "terms.json", link, fifo, self.folder,
                     sealed / ".." / self.path.name, "https://example.invalid/terms.json"):
            with self.subTest(path=path):
                self.cli(path, refused=True)
        self.cli(nested.name, cwd=sealed, refused=True)
        os.link(nested, self.folder / "hardlink.json")
        self.cli("hardlink.json", refused=True)


if __name__ == "__main__":
    unittest.main()
