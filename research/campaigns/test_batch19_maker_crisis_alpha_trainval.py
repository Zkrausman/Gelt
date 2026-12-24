"""Synthetic checks only. No market files or input discovery."""
from contextlib import nullcontext
from fractions import Fraction as F
from unittest.mock import patch
import unittest

from research.campaigns import batch19_maker_crisis_alpha_trainval as c

b = c.b
BTC, ETH = "BTC/USD", "ETH/USD"


def invented(dates):
    return {symbol: [dict(ts=t, o=100, c=100, l=99) for t in dates] for symbol in (BTC, ETH)}


class Boundaries(unittest.TestCase):
    def test_exclusive_cutoff_and_alignment(self):
        dates = b.DATES
        panels = {v: invented(dates) for v in b.VENUES}
        macro = {s: [dict(ts=t) for t in dates] for s in b.b8.FUNDS}
        with patch.object(b.b8, "SESSION_PIN", b.identity(list(dates))):
            self.assertEqual(c.prior.aligned(macro, panels), dates)
            for rows in (macro["SPY"], macro["GLD"], panels["coinbase"][BTC],
                         panels["alpaca"][ETH]):
                rows.append(dict(ts=b.END))
                with self.assertRaisesRegex(ValueError, "cutoff"):
                    c.campaign(macro, panels)
                rows.pop()
        for bad in (dates+(b.END,), dates[:1]+dates[2:]):
            with self.assertRaises(ValueError):
                c.clock(bad)
        with self.assertRaisesRegex(ValueError, "spot alignment"):
            c.spot_signals(invented(dates[:-1]), dates)

    def test_loader_checks_all_headers_before_bars(self):
        # Simulate a bad final header without opening any directory.
        loader = c.crypto.prior
        from pathlib import Path
        good = dict(end=b.END, end_exclusive_utc="2025-09-11T00:00:00Z", timeframe="1d",
                    holdout_materialized=False, trainval={})
        for bad in (dict(end=b.END+1), dict(holdout_materialized=True)):
            with patch.object(b.b7, "directory", side_effect=lambda p: nullcontext(p)), \
                    patch.object(Path, "stat"), patch.object(Path, "lstat"), \
                    patch.object(loader, "private"), patch.object(b.b8, "macro_header", return_value=good), \
                    patch.object(loader, "crypto_header", side_effect=[good, dict(good, **bad)]), \
                    patch.object(b.b8, "macro") as macro, patch.object(b.b7, "crypto") as spot:
                with self.assertRaisesRegex(ValueError, "cutoff"):
                    loader.inputs()
                macro.assert_not_called()
                spot.assert_not_called()

    def test_network_guard(self):
        with self.assertRaises(PermissionError):
            b.offline("socket.connect", ())


class Maker(unittest.TestCase):
    def test_causal_signal_and_no_retry(self):
        dates = b.DATES[:62]
        panel = invented(dates)
        panel[BTC][55]["c"] = 101
        plan = c.spot_signals(panel, dates)
        self.assertIsNone(plan[55])
        self.assertEqual(plan[56], BTC)
        panel[BTC][56]["l"] = 100
        panel[BTC][56]["c"] = 102
        panel[BTC][57]["l"] = 50
        self.assertEqual(c.spot_signals(panel, dates)[:57], plan[:57])
        result = c.spot_book(panel, dates, plan, 1, 100)
        self.assertEqual((result["attempts"], result["crossings"], result["fills"]), (1, 0, 0))
        self.assertEqual(result["fees_usd"], "0")
        self.assertEqual(result["net"], "0")

    def test_strict_trade_through_and_phase(self):
        q = c.Queue(70, 0)
        self.assertIsNone(q.attempt(F(100), F(999, 10)))
        self.assertEqual((q.crossings, q.phase), (0, 0))
        self.assertIsNone(q.attempt(F(100), F(99)))
        self.assertEqual(q.attempt(F(100), F(98)), F(999, 10))
        self.assertEqual(q.crossings, 2)
        with self.assertRaises(ValueError):
            c.Queue(75, 0)

    def test_expected_rates_at_every_prefix(self):
        for rate in c.RATES:
            queues = [c.Queue(rate, i) for i in range(20)]
            for low in (100, 99, 97, 99, 100, 99):
                decisions = [q.attempt(F(100), F(low)) for q in queues]
                expected = 0 if low == 100 else rate//5
                self.assertEqual(sum(p is not None for p in decisions), expected)
                self.assertEqual(set(decisions)-{None}, {F(999, 10)} if expected else set())

    def test_exact_spot_accounting_and_matched_control(self):
        dates = b.DATES[:5]
        panel = invented(dates)
        panel[BTC][3]["o"] = 120
        plan = [None, BTC, BTC, None, None]
        for stress in c.COSTS:
            for pct, reprice in ((None, False), (100, False), (100, True)):
                result = c.spot_book(panel, dates, plan, stress, pct, 0, reprice)
                fee = F((15 if pct and not reprice else 25)*stress, 10000)
                size = 225/(1+fee)
                price = F(999, 10) if pct else F(100)
                gross = size*120/price
                self.assertEqual(F(result["fees_usd"]), size*fee+gross*F(25*stress, 10000))
                self.assertEqual(F(result["final_usd"])+F(result["fees_usd"]), 500+gross-size)
                self.assertEqual((result["fills"], result["sides"]), (1, 2))

    def test_phase_summary_counts_only_crossings(self):
        dates = b.DATES[:6]
        panel = invented(dates)
        panel[ETH][3]["l"] = 100
        plan = [None, BTC, None, ETH, ETH, None]
        taker = c.spot_book(panel, dates, plan, 1)
        self.assertEqual(taker["fills"], 2)
        for p in c.RATES:
            result = c.sensitivity(panel, dates, plan, 1, p, taker)
            self.assertEqual(result["crossings"], 1)
            self.assertEqual(F(result["mean_fills"]), F(p, 100))
            self.assertEqual(sum(r["fills"] for r in result["phases"]), p//5)
            self.assertGreater(F(result["net"]), F(result["matched_taker_net"]))

    def test_terminal_open_exits_without_new_order(self):
        dates = b.DATES[:4]
        panel = invented(dates)
        with self.assertRaises(ValueError):
            c.spot_book(panel, dates, [None, None, None, BTC], 1)
        del panel[BTC][-1]["l"], panel[BTC][-1]["c"]
        result = c.spot_book(panel, dates, [None, None, BTC, None], 1, 100)
        self.assertEqual(result["sides"], 2)


class Crisis(unittest.TestCase):
    def test_nearest_rank_strict_boundaries(self):
        history = list(map(F, range(252)))
        self.assertEqual(c.regime(F(226), history), c.FULL)
        self.assertEqual(c.regime(F(226)+F(1, 10**30), history), c.HALF)
        self.assertEqual(c.regime(F(249), history), c.HALF)
        self.assertEqual(c.regime(F(250), history), c.QUARTER)
        with self.assertRaises(ValueError):
            c.regime(F(251), history[1:])

    def test_previous_252_excludes_current_and_future(self):
        spy = [F(100)]*276
        spy[272] = F(115)
        with patch.object(c, "regime", wraps=c.regime) as calls:
            weights = c.exposure(spy)
            current, history = calls.call_args_list[0].args
            # Use the reference at call time, never the shock's variance.
            self.assertGreater(current, 0)
            self.assertEqual(history, [0]*252)
        self.assertEqual(weights[:273], [1]*273)
        self.assertEqual(weights[273], c.QUARTER)
        spy[273:] = [F(20), F(300), F(900)]
        self.assertEqual(c.exposure(spy)[:274], weights[:274])

    def test_scale_down_rotation_and_floor(self):
        prices = {"TLT": F(100), "GLD": F(125)}
        for cap in (225, 450):
            for stress in c.COSTS:
                fee = F(5*stress, 10000)
                book = c.Fund(F(cap), fee)
                for name, weight in (("TLT", c.FULL), ("TLT", c.HALF), ("TLT", c.QUARTER),
                                     ("GLD", c.HALF), ("GLD", c.FULL), (None, c.FULL)):
                    mark = book.step(prices, name, weight, cap)
                    self.assertIsInstance(mark, F)
                    self.assertEqual(mark+book.fees, cap)
                    if weight == c.QUARTER:
                        if cap == 225:
                            self.assertIsNone(book.symbol)
                            self.assertEqual(book.refused, 1)
                        else:
                            self.assertEqual(book.value(prices), cap*weight/(1+fee))
                self.assertFalse(book.units)
                self.assertEqual(book.cash+book.fees, cap)

    def test_closures_carry_marks_and_slice_costs(self):
        dates = b.DATES[:6]
        calendar = (dates[1], dates[2], dates[5])
        schedule = calendar, ["TLT"]*3
        panel = {"TLT": [{"o": x} for x in (100, 110, 90)]}
        run = c.fund_book(panel, schedule, [c.FULL, c.HALF, c.FULL], dates, 225, 1)
        marks, fees, sides, _, _ = run
        self.assertEqual(marks[2:5], [marks[2]]*3)
        self.assertEqual(sides[-1], 3)
        cut = c.interval(run, dates, 1, 5)
        self.assertEqual(F(cut["fees_usd"]), fees[-1]-fees[1])
        self.assertEqual(F(cut["net"]), marks[-1]/marks[1]-1)
        self.assertEqual(cut["sides"], 2)

    def test_bear_screen_uses_exact_loss(self):
        row = dict(max_dd="1/10", hard=0, peak=0)
        self.assertFalse(c.bear_pass(row))
        row["max_dd"] = str(F(1, 10)-F(1, 10**30))
        self.assertTrue(c.bear_pass(row))
        self.assertFalse(c.bear_pass(dict(row, hard=1)))

    def test_breaker_boundaries(self):
        row = c.measures(list(map(F, (500, 425, 420, 500, 600, 510))), F(0), 0)
        self.assertEqual((row["hard"], row["peak"]), (1, 2))


if __name__ == "__main__":
    unittest.main()
