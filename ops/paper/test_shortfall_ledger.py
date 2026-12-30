"""Synthetic fixture and isolated CLI tests for the parent shortfall ledger."""
from decimal import Decimal, localcontext
from itertools import product
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

from ops.paper import shortfall_ledger as ledger


KEY = dict(venue="test", feed="book", symbol="BTC/USD", parent_id="p1")
START = "2025-07-02T14:30:00Z"
END = "2025-07-02T14:31:00Z"
FIRST = dict(fill_id="a", fill_utc=START, quantity="2", price="101", fee_usd="0.10")
LAST = dict(fill_id="b", fill_utc=END, quantity="4", price="99", fee_usd="0.20")
PARENT = dict(KEY, intent_utc=START, side="buy", quantity="10", fills=[FIRST, LAST])
ENTRY = dict(KEY, horizon_s=0, quote_utc=START, bid="99", ask="101")
MARK = dict(KEY, horizon_s=60, quote_utc=END, bid="102", ask="104")
QUOTES = [ENTRY, MARK]
METRICS = ("signed_execution_bps", "opportunity_cost_unfilled_bps", "fees_bps",
           "total_shortfall_bps", "exposure_completion_bps")


def measure(parent=PARENT, quotes=QUOTES, age=1000):
    return ledger.evaluate([parent], quotes, age)["parents"][0]


def lines(*rows):
    return "".join(json.dumps(row) + "\n" for row in rows)


class Shortfall(unittest.TestCase):
    def assert_metrics(self, row, *expected):
        self.assertEqual(row["status"], "AVAILABLE")
        self.assertEqual(tuple(row[name] for name in METRICS), expected)

    def assert_unavailable(self, row):
        self.assertEqual(row["status"], "UNAVAILABLE")
        for name in (*METRICS, "parent_notional_usd"):
            self.assertIsNone(row[name])

    def test_partial_costs_are_parent_weighted_and_fees_do_not_flip(self):
        row = measure()
        self.assertEqual(row["parent_notional_usd"], "1000")
        self.assertEqual(row["filled_notional_usd"], "598")
        self.assertEqual(row["filled_quantity"], "6")
        self.assertEqual(row["unfilled_quantity"], "4")
        self.assertEqual(row["fees_usd"], "0.3")
        self.assert_metrics(row, "-20", "120", "3", "103", "6000")
        self.assert_metrics(measure(dict(PARENT, side="sell")), "20", "-120", "3", "-97", "6000")

    def test_total_matches_ideal_minus_actual_marked_wealth(self):
        for side, filled, price, mark in product(("buy", "sell"), range(11),
                                                  ("99.25", "100", "101.50"), ("95", "100", "107")):
            with self.subTest(side=side, filled=filled, price=price, mark=mark):
                fills = [dict(FIRST, quantity=str(filled), price=price)] if filled else []
                row = measure(dict(PARENT, side=side, fills=fills), [ENTRY, dict(MARK, bid=mark, ask=mark)])
                direction = 1 if side == "buy" else -1
                ideal = direction * 10 * (Decimal(mark) - 100)
                actual = direction * filled * (Decimal(mark) - Decimal(price))
                if filled:
                    actual -= Decimal("0.10")
                self.assertEqual(Decimal(row["total_shortfall_bps"]), (ideal - actual) * 10)

    def test_no_fill_and_full_fill(self):
        for side, cost in (("buy", "300"), ("sell", "-300")):
            self.assert_metrics(measure(dict(PARENT, side=side, fills=[])), "0", cost, "0", cost, "0")
        full = dict(PARENT, quantity="6")
        self.assert_metrics(measure(full), "-33." + "3" * 78, "0", "5", "-28." + "3" * 78, "10000")
        self.assert_unavailable(measure(full, [ENTRY]))
        self.assert_unavailable(measure(dict(PARENT, fills=[]), [MARK]))

    def test_inclusive_clock_and_no_future_fills_or_fees(self):
        late = dict(LAST, fill_id="c", fill_utc="2025-07-02T14:31:00.000000001Z",
                    quantity="4", price="999", fee_usd="42")
        row = measure(dict(PARENT, fills=[late, LAST, FIRST]))
        self.assertEqual(row["fill_count"], 2)
        self.assertEqual(row, measure())

    def test_exact_sub_cent_prices_and_fractional_sizes(self):
        parent = dict(PARENT, quantity="0.0000000000000004", fills=[
            dict(FIRST, price="1.0000000000000001", quantity="0.0000000000000002", fee_usd="0")])
        quotes = [dict(ENTRY, bid="1", ask="1"),
                  dict(MARK, bid="0.9999999999999998", ask="1")]
        with localcontext() as ctx:
            ctx.prec = 2
            row = measure(parent, quotes)
        self.assertEqual(row["mark_60s"]["midpoint"], "0.9999999999999999")
        self.assert_metrics(row, "0.0000000000005", "-0.0000000000005", "0", "0", "5000")

    def test_recurring_terms_combined_in_dollars(self):
        parent = dict(PARENT, quantity="3", fills=[dict(FIRST, quantity="1", fee_usd="0.01")])
        row = measure(parent, [ENTRY, dict(MARK, bid="100.995", ask="100.995")])
        self.assert_metrics(row, "33." + "3"*78, "66." + "3"*78, "0." + "3"*80, "100", "3333." + "3"*76)

    def test_both_slots_fail_closed(self):
        for quote, other, field, stale, future in (
            (ENTRY, MARK, "arrival", "2025-07-02T14:29:58.999999999Z", "2025-07-02T14:30:00.000000001Z"),
            (MARK, ENTRY, "mark_60s", "2025-07-02T14:30:58.999999999Z", "2025-07-02T14:31:00.000000001Z"),
        ):
            missing_bid = quote.copy()
            del missing_bid["bid"]
            for reason, candidates in [
                ("missing", []), ("ambiguous", [quote, quote]),
                ("crossed", [dict(quote, bid="105")]), ("future", [dict(quote, quote_utc=future)]),
                ("stale", [dict(quote, quote_utc=stale)]), ("malformed", [missing_bid]),
                ("malformed", [dict(quote, extra="x")]),
                *[("malformed", [dict(quote, ask=x)]) for x in (None, 1, True, "0", "-2", "NaN", "1e3")],
            ]:
                with self.subTest(field=field, candidates=candidates):
                    row = measure(quotes=[other, *candidates])
                    self.assert_unavailable(row)
                    self.assertEqual(row[field]["reason"], reason)

    def test_age_threshold_is_inclusive_at_nanosecond_resolution(self):
        quotes = [dict(ENTRY, quote_utc="2025-07-02T14:29:59Z"),
                  dict(MARK, quote_utc="2025-07-02T14:30:59Z")]
        row = measure(quotes=quotes)
        self.assertEqual(row["arrival"]["age_ns"], 10**9)
        self.assertEqual(row["mark_60s"]["age_ns"], 10**9)
        self.assertEqual(row["status"], "AVAILABLE")
        self.assert_unavailable(measure(quotes=quotes, age=999))
        self.assertEqual(measure(age=0)["status"], "AVAILABLE")
        for age in (-1, True, 60000):
            with self.assertRaises(ValueError):
                measure(age=age)

    def test_no_cross_parent_or_market_substitution(self):
        for name in KEY:
            self.assert_unavailable(measure(quotes=[ENTRY, dict(MARK, **{name: "other"})]))
        second = dict(PARENT, parent_id="p2", fills=[])
        quotes = [dict(ENTRY, parent_id="p2"), dict(MARK, parent_id="p2", bid="bad"), *QUOTES]
        rows = ledger.evaluate([second, PARENT], quotes)["parents"]
        self.assert_unavailable(rows[0])
        self.assertEqual(rows[1], measure())

    def test_reject_invalid_or_ambiguous_intents(self):
        for parent in (dict(PARENT, quantity="5"), dict(PARENT, quantity="0"), dict(PARENT, quantity=10),
                       dict(PARENT, side="BUY"), dict(PARENT, fills=None), dict(PARENT, fills=[FIRST, FIRST]),
                       dict(PARENT, intent_utc="2025-09-10T23:59:00Z", fills=[]),
                       dict(PARENT, intent_utc="2025-09-11T00:00:00Z", fills=[])):
            with self.subTest(parent=parent), self.assertRaises(ValueError):
                measure(parent)
        for change in (dict(fill_utc="2025-07-02T14:29:59Z"), dict(fee_usd="-1"), dict(price="NaN"),
                       dict(quantity="0"), dict(price=101), dict(fee_usd=None), dict(extra=True)):
            with self.subTest(change=change), self.assertRaises(ValueError):
                measure(dict(PARENT, fills=[dict(FIRST, **change)]))
        for parents in ([], [PARENT, dict(PARENT, fills=[])], [PARENT, dict(PARENT, parent_id="p2")]):
            with self.assertRaises(ValueError):
                ledger.evaluate(parents, QUOTES)

    def cli(self, intents=lines(PARENT), quotes=lines(*QUOTES), *args):
        with tempfile.TemporaryDirectory() as temp:
            source, book = Path(temp, "parents.jsonl"), Path(temp, "quotes.jsonl")
            source.write_text(intents, encoding="utf-8")
            if quotes is not None:
                book.write_text(quotes, encoding="utf-8")
            return subprocess.run([sys.executable, "-ISB", ledger.__file__, "--intents", str(source),
                                   "--quotes", str(book), *args], capture_output=True, env={}, text=True)

    def test_isolated_cli(self):
        result = self.cli()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stderr, "")
        report = json.loads(result.stdout)
        self.assertIs(report["tier3_locked"], True)
        self.assertIs(report["activation"], False)
        self.assertIs(report["paper_queue_fill_proven"], False)
        self.assertEqual(report["status"], "NOT_QUALIFIED")
        self.assertEqual(report["route"], "ROUTE_SHADOW_ONLY")
        self.assertEqual(report["evidence"], "synthetic")
        self.assert_metrics(report["parents"][0], "-20", "120", "3", "103", "6000")
        self.assertEqual(result.stdout, self.cli(quotes=lines(MARK, ENTRY)).stdout)

    def test_unreadable_quote_file_never_partially_scores(self):
        for bad in (None, "", lines(*QUOTES) + "{", lines(*QUOTES, {}), lines(*QUOTES, None),
                    lines(ENTRY, dict(MARK, horizon_s=False)), lines(*QUOTES).replace('"99"', '99.0'),
                    lines(*QUOTES).replace('"99"', 'NaN'), lines(*QUOTES).replace('"99"', '"99","bid":"98"')):
            with self.subTest(bad=bad):
                result = self.cli(quotes=bad)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assert_unavailable(json.loads(result.stdout)["parents"][0])

    def test_quote_clock_checked_before_matching_or_deduplication(self):
        for candidate in (dict(ENTRY, parent_id="other"), ENTRY, MARK):
            for stamp in (None, "bad", "2025-09-11T00:00:00Z"):
                with self.subTest(quote=candidate, stamp=stamp):
                    quote = dict(candidate, quote_utc=stamp)
                    if stamp is None:
                        del quote["quote_utc"]
                    result = self.cli(quotes=lines(*QUOTES, quote))
                    self.assertEqual(result.returncode, 0, result.stderr)
                    row = json.loads(result.stdout)["parents"][0]
                    self.assert_unavailable(row)
                    self.assertEqual(row["reason"], "invalid_quote_file")

    def test_bad_intent_file_and_age_fail_without_output(self):
        for bad in ("", lines(PARENT) + "{", lines(PARENT).replace('"101"', '101.0'),
                    lines(PARENT).replace('"0.10"', 'Infinity')):
            result = self.cli(intents=bad)
            self.assertNotEqual(result.returncode, 0)
            self.assertEqual(result.stdout, "")
        result = self.cli(lines(PARENT), lines(*QUOTES), "--max-quote-age-ms", "60000")
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(result.stdout, "")


if __name__ == "__main__":
    unittest.main()
