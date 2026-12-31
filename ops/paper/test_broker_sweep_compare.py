"""Synthetic, local-only sweep comparisons."""
from decimal import Decimal, localcontext
from itertools import product
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

from ops.paper import broker_sweep_compare as sweep


BIL = dict(net_yield_pct="4.50", expense_ratio_pct="0.15")
GRID = dict(
    tier3_locked=True, options_live_unlock_usd="2500.00",
    cash_usd=["50.00", "225.00", "500.00", "2500.00"],
    hold_days=[5, 10, 20, 45, 90, 180],
    sweep_apy_pct=["0.00", "3.50", "4.25"], cost_bps_per_side=["5", "10", "15"],
    etfs={"BIL": BIL, "SGOV": dict(net_yield_pct="4.25", expense_ratio_pct="0.09")})
SMALL = dict(GRID, cash_usd=["50.00"], hold_days=[72, 73, 74], sweep_apy_pct=["3.50"],
             cost_bps_per_side=["10"], etfs={"BIL": BIL})


def rows(**changes):
    return sweep.compare(dict(SMALL, **changes))["rows"]


class Comparison(unittest.TestCase):
    def test_full_matrix(self):
        report = sweep.compare(GRID)
        self.assertIs(report["tier3_locked"], True)
        self.assertEqual(report["options_live_unlock_usd"], "2500.00")
        self.assertIn("ACT/365", report["model"])
        fields = ("etf", "cash_usd", "hold_days", "sweep_apy_pct", "cost_bps_per_side")
        expected = set(product(GRID["etfs"], *(GRID[k] for k in fields[1:])))
        self.assertEqual(len(report["rows"]), 432)
        for row in report["rows"]:
            key = tuple(row[name] for name in fields)
            expected.remove(key)
            symbol, cash, days, rate, cost = key
            fund = GRID["etfs"][symbol]
            self.assertEqual(row["expense_ratio_pct"], fund["expense_ratio_pct"])
            spread = Decimal(fund["net_yield_pct"]) - Decimal(rate)
            principal = Decimal(cash)
            carry = principal * spread * days / 100
            charge = principal * Decimal(cost) / 10000 * 2
            delta365 = carry - 365 * charge
            self.assertEqual(Decimal(row["net_difference_usd_x365"]), delta365)
            self.assertEqual(Decimal(row["net_difference_usd"]), round(delta365 / 365, 2))
            preferred = "tbill_etf" if delta365 > 0 else "broker_usd_sweep"
            self.assertEqual(row["preferred_vehicle"], preferred)
            first = row["minimum_hold_days"]
            if spread <= 0:
                self.assertIsNone(first)
            else:
                self.assertGreater(principal * spread * first / 100, charge * 365)
                self.assertLessEqual(principal * spread * (first - 1) / 100, charge * 365)
        self.assertFalse(expected)

    def test_strict_crossing_despite_cent_display(self):
        before, tie, after = rows()
        self.assertEqual([r["net_difference_usd"] for r in (before, tie, after)], ["0.00"] * 3)
        self.assertEqual([r["net_difference_usd_x365"] for r in (before, tie, after)], ["-0.5", "0", "0.5"])
        self.assertEqual(tie["minimum_hold_days"], 74)
        self.assertEqual(before["preferred_vehicle"], "broker_usd_sweep")
        self.assertEqual(tie["preferred_vehicle"], "broker_usd_sweep")
        self.assertEqual(after["preferred_vehicle"], "tbill_etf")
        changed = rows(etfs={"BIL": dict(BIL, expense_ratio_pct="0.00")})
        self.assertEqual([dict(r, expense_ratio_pct="0.00") for r in rows()], changed)

    def test_zero_cost_and_nonpositive_spread(self):
        result = rows(cost_bps_per_side=["0"], hold_days=[1], sweep_apy_pct=["5", "4.50", "0"])
        self.assertEqual([r["minimum_hold_days"] for r in result], [1, None, None])
        self.assertEqual([r["preferred_vehicle"] for r in result],
                         ["tbill_etf", "broker_usd_sweep", "broker_usd_sweep"])

    def test_precision_and_half_even_display(self):
        with localcontext() as ctx:
            ctx.prec = 3
            result = rows(hold_days=[73], cost_bps_per_side=["9.9999999999999999", "10.0000000000000001"])
            self.assertEqual([r["minimum_hold_days"] for r in result], [73, 74])
            self.assertEqual([r["preferred_vehicle"] for r in result], ["tbill_etf", "broker_usd_sweep"])
            result = rows(hold_days=[365], cost_bps_per_side=["0"], sweep_apy_pct=["4.47", "4.49"])
            self.assertEqual([r["net_difference_usd"] for r in result], ["0.02", "0.00"])

    def test_validation(self):
        invalid = [dict(tier3_locked=x) for x in (False, 1, "true")]
        invalid += [dict(options_live_unlock_usd=x) for x in ("2500", "2499.99", 2500)]
        invalid += [dict(hold_days=[x]) for x in (True, 0, -1, "5", 10**9)]
        invalid += [dict(cash_usd=["0"]), dict(cash_usd=["1.001"]), dict(etfs={}),
                    dict(etfs={"SHV": BIL}), dict(etfs={"BIL": dict(BIL, gross_pct="5")}),
                    dict(sweep_apy_pct=["3", "3.00"]), dict(hold_days=[]), dict(activation=True),
                    dict(hold_days=list(range(1, sweep.MAX_ROWS + 2)))]
        for value in ("-1", "-0", "1e2", "NaN", "Infinity", "+5", ".5", "5.", " 5", "01", 5, True, None):
            invalid.extend({field: [value]} for field in ("cash_usd", "sweep_apy_pct", "cost_bps_per_side"))
            for field in BIL:
                invalid.append(dict(etfs={"BIL": dict(BIL, **{field: value})}))
        for changes in invalid:
            with self.subTest(changes=changes), self.assertRaises(ValueError):
                rows(**changes)
        for name in SMALL:
            with self.subTest(missing=name), self.assertRaises(ValueError):
                sweep.compare({k: v for k, v in SMALL.items() if k != name})


class Command(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root = Path(folder.name)
        self.path = self.root / "example.json"
        self.path.write_text(json.dumps(SMALL, indent=2))

    def cli(self, *args):
        return subprocess.run([sys.executable, "-I", "-B", sweep.__file__, "--fixture", self.path, *args],
                              capture_output=True, text=True, timeout=2)

    def test_formats(self):
        default = self.cli()
        self.assertEqual(default.returncode, 0, default.stderr)
        self.assertEqual(default.stdout, self.cli("--format", "json").stdout)
        self.assertEqual(json.loads(default.stdout), sweep.compare(SMALL))
        md = self.cli("--format", "md")
        self.assertEqual(md.returncode, 0, md.stderr)
        self.assertEqual(md.stdout, self.cli("--format", "md").stdout)
        self.assertIn("ACT/365", md.stdout)
        self.assertIn("tier3_locked: true", md.stdout)
        self.assertIn("| 73 | 74 | 0.00 | broker_usd_sweep |", md.stdout)
        self.assertIn("| 74 | 74 | 0.00 | tbill_etf |", md.stdout)
        self.assertIn("| never |", sweep.markdown(sweep.compare(GRID)))

    def test_malformed_input_no_partial_output(self):
        for raw in (b"{", b"\xff", b'{"tier3_locked":false,"tier3_locked":true}',
                    b'{"apy":3.5}', b'{"apy":NaN}', b'{"a":{"x":1,"x":1}}'):
            self.path.write_bytes(raw)
            with self.assertRaises(ValueError):
                sweep.read_fixture(self.path)
        self.path.write_text(json.dumps(dict(SMALL, tier3_locked=False)))
        result = self.cli()
        self.assertEqual(result.returncode, 2)
        self.assertEqual(result.stdout, "")
        self.assertEqual(result.stderr, "Invalid local sweep fixture\n")

    def test_regular_file_and_size_limit(self):
        alias = self.root / "alias"
        alias.symlink_to(self.path)
        nested = self.root / "nested"
        nested.symlink_to(self.root, target_is_directory=True)
        fifo = self.root / "fifo"
        os.mkfifo(fifo)
        for bad in (alias, nested / self.path.name, self.root, fifo):
            with self.subTest(path=bad), self.assertRaises((ValueError, OSError)):
                sweep.read_fixture(bad)
        self.path.write_bytes(self.path.read_bytes().ljust(sweep.LIMIT))
        self.assertEqual(sweep.read_fixture(self.path), SMALL)
        with self.path.open("ab") as stream:
            stream.write(b" ")
        with self.assertRaises(ValueError):
            sweep.read_fixture(self.path)


if __name__ == "__main__":
    unittest.main()
