"""Independent synthetic fixtures only. Never materialize the registered holdout."""
import json
import unittest
from unittest.mock import patch

from research.campaigns import batch4_ensemble as b
from research.datalake import lake


class Campaign(unittest.TestCase):
    def test_registration_and_repeat_refusal(self):
        self.assertEqual(b.digest(b.PROTOCOL), b.PROTOCOL_SHA256)
        self.assertEqual(b.PROTOCOL["N_trials"], len(b.TRIALS))
        self.assertNotIn("ab", b.TRIALS)
        with patch.object(b, "REPORT") as path, patch.object(b, "panel") as generate:
            path.with_suffix.return_value.exists.return_value = False
            path.with_suffix.return_value.is_symlink.return_value = False
            path.open.side_effect = FileExistsError
            with self.assertRaises(FileExistsError):
                b.release()
            path.open.assert_called_once_with("xb")
            generate.assert_not_called()

    def test_partition_and_causality(self):
        a = b.panel(91, 92, 9)
        z = b.panel(91, 93, 9)
        for symbol in a:
            self.assertEqual(a[symbol][:152*24], z[symbol][:152*24])
            self.assertNotEqual(a[symbol][-1], z[symbol][-1])
        short = b.panel(91, 92, 8)
        for symbol in a:
            self.assertEqual(short[symbol], a[symbol][:-24])
        for paths in (short, a):
            prices = b.rotation._prices(b.daily(paths, "2000-01-01T00:00:00Z"))
            books = b.books_for(prices, paths[b.BTC], 5)
            if paths is short:
                early = books
            else:
                for key in books:
                    self.assertEqual(books[key]["returns"][:-1], early[key]["returns"])

    def test_hourly_entry_on_next_open(self):
        bars = [(100, 100, 100, 100)] * (152*24 + 24)
        bars[152*24] = (100, 120, 100, 120)
        bars[152*24+1:] = [(120, 120, 120, 120)] * 23
        for bp in (5, 10, 15):
            row = b.hourly_book(bars, bp/10000)
            self.assertEqual(row["trades"], 1)
            self.assertAlmostEqual(row["returns"][0], .9975/(1+bp/10000)-1)

    def test_static_capital_and_drawdown(self):
        books = {"a": dict(returns=[1., -.5], trades=2), "b": dict(returns=[0., 0.], trades=0)}
        mixed = b.blend(books, {"a": .5, "b": .5})
        self.assertEqual(mixed["returns"], [.5, -1/3])
        self.assertEqual(mixed["trades"], 2)
        self.assertAlmostEqual(b.metrics(mixed["returns"])["max_dd"], 1/3)
        self.assertIsNone(b.metrics([0.]*10)["sharpe"])

    def test_guard_and_matrix(self):
        books = {k: dict(returns=[.01*i, -.005]*80, trades=20)
                 for i, k in enumerate([*b.TRIALS, "ab"], 1)}
        books["hourly"]["trades"] = 14
        with patch.object(b, "spa") as spa:
            result = b.infer(books, b.comparison(books))
            self.assertEqual(result["family"], b.stats.SHORT)
            self.assertEqual(result["overlay"], b.stats.SHORT)
            spa.assert_not_called()
        books["hourly"]["trades"] = 15
        with patch.object(b, "spa", wraps=b.spa) as check, patch.object(b, "pbo", wraps=b.pbo) as pbo:
            b.infer(books, b.comparison(books))
            expected = list(zip(*(books[k]["returns"] for k in b.TRIALS)))
            pbo.assert_called_once_with(expected)
            self.assertEqual(check.call_args_list[0].args, (expected, books["ab"]["returns"]))
            self.assertEqual(check.call_args_list[0].kwargs["n_trades"], [15, 20, 20, 20])
            self.assertEqual(check.call_args_list[1].args[0], list(zip(books["overlay"]["returns"])))

    def test_generated_schema_and_determinism(self):
        def fixture():
            scored = b.score(b.panel(31, 32, 16), "2000-01-01T00:00:00Z")
            return b.document(scored, {})
        report = fixture()
        encoded = lake.encode(report)
        self.assertEqual(encoded, lake.encode(fixture()))
        self.assertIn(report["verdict"], b.render(report))
        self.assertEqual(report["schema"], "gelt.batch4.ensemble.v1")
        self.assertIsNone(report["historical_metrics"])
        self.assertFalse(report["scored"]["passed"])
        self.assertEqual(set(report["scored"]["runs"]), {"1x", "2x", "3x"})
        for run in json.loads(encoded)["scored"]["runs"].values():
            self.assertEqual(set(run["summary"]), {*b.TRIALS, "ab"})
            self.assertEqual(sum(x["ab"]["days"] for x in run["regimes"].values()), 16)
            self.assertEqual(len(run["correlation"]), 5)
            self.assertTrue(all(len(row) == 5 for row in run["correlation"].values()))

    def test_stress_interpolation(self):
        tape = b.stress.generate("flash", seed=87)
        bars = b.interpolate(tape)
        self.assertEqual(len(bars), 24*len(tape))
        rows = b.daily({b.BTC: bars}, tape[0]["t"])[b.BTC]
        for day, row in zip(tape, rows, strict=True):
            self.assertEqual(row, {key: day[key] for key in row})
