"""Synthetic-only checks for the offline markout command."""
import ast
from decimal import localcontext
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

from ops.paper import markout_diagnostic as diagnostic


KEY = dict(venue="test", feed="book-A", fill_id="example")
FILL = dict(KEY, side="buy", price="99.98", notional_usd="225", fill_utc="2025-07-02T14:30:00Z")
ENTRY = dict(KEY, horizon_s=0, quote_utc=FILL["fill_utc"], bid="99.98", ask="100.02")
SHORT = dict(KEY, horizon_s=15, quote_utc="2025-07-02T14:30:15Z", bid="99.68", ask="99.72")
LONG = dict(KEY, horizon_s=60, quote_utc="2025-07-02T14:31:00Z", bid="100.08", ask="100.12")
QUOTES = [ENTRY, SHORT, LONG]
SCRIPT = Path(diagnostic.__file__).absolute()


def measure(quotes=QUOTES, fill=FILL, **options):
    return diagnostic.evaluate([fill], quotes, **options)["fills"][0]


class Markout(unittest.TestCase):
    def test_sell_and_modeled_bid(self):
        row = measure(fill=dict(FILL, side="sell", price="100.02"), maker_fee_bps="0.25", taker_fee_bps="1")
        self.assertEqual(row["fill_cost_bps"], "-2")
        self.assertEqual(row["adverse_move_15s_bps"], "-30")
        self.assertEqual(row["net_markout_15s_bps"], "-32")
        self.assertEqual(row["adverse_move_60s_bps"], "10")
        self.assertEqual(row["net_markout_60s_bps"], "8")
        later = row["horizons"]["60s"]
        self.assertEqual(later["modeled_taker_price"], "99.98")
        self.assertEqual(later["fee_sensitivity"]["2x"],
                         dict(maker_net_bps="8.5", modeled_taker_net_bps="14", maker_savings_bps="5.5"))

    def test_decimal_precision_without_ambient_rounding(self):
        with localcontext() as context:
            context.prec = 3
            row = measure([ENTRY, dict(SHORT, bid="99.7000000000000001", ask="99.7000000000000002")])
        self.assertEqual(row["horizons"]["15s"]["midpoint"], "99.70000000000000015")
        self.assertEqual(row["net_markout_15s_bps"], "27.999999999999985")
        self.assertNotIn("fee_sensitivity", row["horizons"]["15s"])

    def test_shared_entry_denominator_and_recurring_quotients(self):
        row = measure([dict(ENTRY, bid="2.99", ask="3.01"),
                       dict(SHORT, bid="2.98", ask="2.98"),
                       dict(LONG, bid="2.99", ask="2.99")], fill=dict(FILL, price="2.99"))
        self.assertEqual(row["fill_cost_bps"], "-33." + "3" * 78)
        self.assertEqual(row["adverse_move_15s_bps"], "66." + "6" * 77 + "7")
        self.assertEqual(row["net_markout_15s_bps"], "33." + "3" * 78)
        self.assertEqual(row["net_markout_60s_bps"], "0")

    def test_missing_mismatched_stale_ambiguous_and_inverted(self):
        invalid = [[], [SHORT, SHORT], [dict(SHORT, ask="99")], [dict(SHORT, bid="0")],
                   [dict(SHORT, quote_utc="2025-07-02T14:30:13.999999999Z")],
                   [dict(SHORT, quote_utc="2025-07-02T14:30:15.000000001Z")]]
        for name in KEY:
            invalid.append([dict(SHORT, **{name: "other"})])
        for samples in invalid:
            with self.subTest(samples=samples):
                row = measure([LONG, *samples, ENTRY], maker_fee_bps="1", taker_fee_bps="3")
                self.assertEqual(row["horizons"]["15s"], {"status": "unavailable"})
                self.assertIsNone(row["net_markout_15s_bps"])
                self.assertIsNone(row["adverse_move_15s_bps"])
                self.assertEqual(row["net_markout_60s_bps"], "-12")
                self.assertEqual(row["fill_cost_bps"], "-2")

    def test_millisecond_boundary_and_no_forward_fill(self):
        quotes = [ENTRY, dict(SHORT, quote_utc="2025-07-02T14:30:14.999Z")]
        self.assertEqual(measure(quotes, max_quote_age_ms=1)["net_markout_15s_bps"], "28")
        self.assertIsNone(measure(quotes, max_quote_age_ms=0)["net_markout_15s_bps"])
        self.assertEqual(measure(quotes)["horizons"]["60s"], {"status": "unavailable"})

    def test_entry_is_required_and_causal(self):
        for entry in [[], [dict(ENTRY, feed="another")], [dict(ENTRY, ask="1")],
                      [dict(ENTRY, quote_utc="2025-07-02T14:29:58Z")],
                      [dict(ENTRY, quote_utc="2025-07-02T14:30:00.000000001Z")]]:
            with self.subTest(entry=entry):
                row = measure([*entry, LONG, SHORT])
                self.assertEqual(row["entry_status"], "unavailable")
                self.assertIsNone(row["fill_cost_bps"])
                for slot in row["horizons"].values():
                    self.assertEqual(slot, {"status": "unavailable"})

    def test_fill_isolation_and_order(self):
        other = dict(FILL, fill_id="other")
        rows = diagnostic.evaluate([other, FILL], [*QUOTES, dict(ENTRY, fill_id="other")])["fills"]
        self.assertEqual([r["fill_id"] for r in rows], ["other", "example"])
        self.assertIsNone(rows[0]["net_markout_60s_bps"])
        self.assertEqual(rows[1]["net_markout_60s_bps"], "-12")

    def test_exclusive_boundary_without_reading_any_tape(self):
        for path in ("/fixtures/Holdout/a", "/fixtures/sealed/a", "/fixtures/2025-09-11.jsonl"):
            with self.assertRaises(ValueError):
                diagnostic.check_path(Path(path))
        with self.assertRaises(ValueError):
            diagnostic.stamp("2025-09-11T00:00:00Z")
        at = "2025-09-10T23:59:45Z"
        row = measure([dict(ENTRY, quote_utc=at), dict(SHORT, quote_utc="2025-09-10T23:59:59Z")],
                      fill=dict(FILL, fill_utc=at))
        self.assertEqual(row["horizons"]["15s"], {"status": "unavailable"})

    def test_bad_parameters_and_rows(self):
        for option in [dict(max_quote_age_ms=x) for x in (-1, True, 15000)] + [
                dict(maker_fee_bps="1"), dict(taker_fee_bps="2"),
                dict(maker_fee_bps="-1", taker_fee_bps="0"), dict(maker_fee_bps="0", taker_fee_bps="5000")]:
            with self.subTest(option=option), self.assertRaises(ValueError):
                measure(**option)
        for change in [dict(price=x) for x in ("NaN", "0", "1e3", 100)] + [
                dict(fill_utc="2025-02-30T00:00:00Z"), dict(side="BUY"), dict(notional_usd="0"),
                dict(fill_id=""), dict(override=True)]:
            with self.subTest(change=change), self.assertRaises(ValueError):
                measure(fill=dict(FILL, **change))
        for bad in (True, 30, "15"):
            with self.assertRaises(ValueError):
                measure([dict(SHORT, horizon_s=bad)])

    def test_offline_imports_and_no_float_literals(self):
        tree = ast.parse(SCRIPT.read_text())
        for node in ast.walk(tree):
            if isinstance(node, ast.Import):
                self.assertTrue({a.name for a in node.names} <= {"argparse", "json", "os", "re", "stat", "sys"})
            if isinstance(node, ast.ImportFrom):
                self.assertIn(node.module, {"datetime", "decimal", "pathlib"})
            if isinstance(node, ast.Constant):
                self.assertNotIsInstance(node.value, float)


class Command(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.fills = self.root / "fills.jsonl"
        self.quotes = self.root / "quotes.jsonl"
        self.fills.write_text(json.dumps(FILL) + "\n")
        self.quotes.write_text("".join(json.dumps(row) + "\n" for row in QUOTES))

    def cli(self, *args, fills=None, quotes=None, refused=False):
        run = subprocess.run([sys.executable, "-IS", SCRIPT, "--fills", fills or self.fills,
                              "--quotes", quotes or self.quotes, *args],
                             text=True, capture_output=True, env={}, timeout=10)
        if refused:
            self.assertIn(run.returncode, (1, 2), run.stderr)
            self.assertEqual(run.stdout, "")
            self.assertNotIn("Traceback", run.stderr)
            return
        self.assertEqual(run.returncode, 0, run.stderr)
        self.assertEqual(run.stderr, "")
        report = json.loads(run.stdout)
        self.assertIs(report["tier3_locked"], True)
        self.assertIs(report["paper_queue_fill_proven"], False)
        self.assertIs(report["activation"], False)
        return report

    def test_canonical_buy_and_fee_sensitivity(self):
        args = ("--maker-fee-bps", "1", "--taker-fee-bps", "3", "--max-quote-age-ms", "0")
        before = self.fills.read_bytes(), self.quotes.read_bytes()
        report = self.cli(*args)
        self.assertEqual(report, self.cli(*args))
        self.assertEqual(before, (self.fills.read_bytes(), self.quotes.read_bytes()))
        self.assertEqual(report["max_quote_age_ms"], 0)
        row, = report["fills"]
        self.assertEqual(row["notional_usd"], "225")
        self.assertEqual(row["entry_midpoint"], "100")
        self.assertEqual(row["fill_cost_bps"], "-2")
        self.assertEqual(row["adverse_move_15s_bps"], "30")
        self.assertEqual(row["net_markout_15s_bps"], "28")
        self.assertEqual(row["adverse_move_60s_bps"], "-10")
        self.assertEqual(row["net_markout_60s_bps"], "-12")
        short = row["horizons"]["15s"]
        self.assertEqual(short["status"], "available")
        self.assertEqual(short["modeled_taker_price"], "100.02")
        self.assertEqual(short["fee_sensitivity"], {
            "1x": dict(maker_net_bps="29", modeled_taker_net_bps="35", maker_savings_bps="6"),
            "2x": dict(maker_net_bps="30", modeled_taker_net_bps="38", maker_savings_bps="8")})

    def test_no_quotes_still_locked(self):
        self.quotes.write_text("")
        self.assertEqual(self.cli()["fills"][0]["entry_status"], "unavailable")

    def test_refuse_leaf_and_parent_links(self):
        link = self.root / "linked"
        link.symlink_to(self.root, target_is_directory=True)
        self.cli(fills=link / self.fills.name, refused=True)
        leaf = self.root / "alias.jsonl"
        leaf.symlink_to(self.quotes)
        self.cli(quotes=leaf, refused=True)

    def test_refuse_duplicate_id_bad_json_and_flags(self):
        self.cli("--max-quote-age-ms", "1", "--max-quote-age-ms", "2", refused=True)
        self.cli("--maker-fee-bps", "1", refused=True)
        line = json.dumps(FILL)
        for raw in ("", line + "\n" + json.dumps(dict(FILL, venue="second")),
                    line.replace('"99.98"', '99.98'), line.replace('"99.98"', 'NaN'),
                    line[:-1] + ', "price":"1"}'):
            self.fills.write_text(raw)
            self.cli(refused=True)


if __name__ == "__main__":
    unittest.main()
