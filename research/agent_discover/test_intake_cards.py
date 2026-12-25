"""Invented cards only, including the factory boundary and stdin CLI."""
from io import BytesIO, StringIO, TextIOWrapper
from pathlib import Path
import socket
import sys
import tempfile
import unittest
from unittest.mock import patch

from research.agent_discover import intake_cards as intake
from research.factory import generator
from research.factory.ledger import decode, encode, identity
from research.intake import v5_1


def card(**changes):
    packet = dict(v5_1.FIXED, feature="bollinger_reversion", timeframe="1d",
                  symbols=["BTC/USD"], window=23, top_k=0, band_mult_bps=20000,
                  atr_period=14, atr_mult_bps=30000, target_vol_bps=100)
    row = dict(asset_class="crypto", as_of="2025-09-10", packet=packet,
               citations=["https://example.org/synthetic"], rationale="Synthetic shock may reverse.",
               entry_cents=15000, turnover_year=30, gross_bps=230, net_bps_2x=150)
    return dict(row, **changes)


def variant(**fields):
    return card(packet=dict(card()["packet"], **fields))


def etf(**changes):
    packet = dict(card()["packet"], feature="synthetic_spread", symbols=["TLT", "GLD"])
    return dict(card(asset_class="etf", packet=packet, entry_cents=10000, turnover_year=60,
                     gross_bps=21, net_bps_2x=1), **changes)


class Intake(unittest.TestCase):
    def setUp(self):
        for name in ("socket", "getaddrinfo", "create_connection"):
            self.enterContext(patch.object(socket, name, side_effect=AssertionError("network")))
        self.enterContext(patch.object(intake, "read", return_value=synthetic_ledger().encode()))
        self.out = Path(self.enterContext(tempfile.TemporaryDirectory())) / "run"

    def run_cli(self, raw):
        with patch.object(sys, "stdin", TextIOWrapper(BytesIO(raw))), \
                patch.object(sys, "stdout", TextIOWrapper(BytesIO())) as out, \
                patch.object(sys, "stderr", StringIO()):
            intake.main(["--out", str(self.out)])
            return decode(out.buffer.getvalue())

    def reject(self, *rows):
        for row in rows:
            with self.subTest(row=row), self.assertRaises(ValueError):
                intake.screen(encode(row))

    def test_factory_roundtrip(self):
        rows = [card(), variant(window=24), variant(window=25)]
        receipt = self.run_cli(b"".join(map(encode, rows)))
        path = self.out / "proposals.jsonl"
        candidates, gaps, count = generator.intake(path, None, 3)
        self.assertEqual((count, gaps), (3, []))
        self.assertEqual(receipt["proposal_ids"], [r["sha256"] for r in candidates])
        self.assertEqual(receipt["status"], "NOT_QUALIFIED")
        self.assertEqual(path.read_bytes(), b"".join(map(encode, intake.screen(encode(rows[::-1]))[0])))
        with self.assertRaises(SystemExit):
            self.run_cli(encode(card()))
        self.assertEqual(len(path.read_bytes().splitlines()), 3)

    def test_missing(self):
        rows = [etf(), variant(stop="synthetic_stop"), variant(feature="unregistered")]
        receipt = self.run_cli(encode(rows))
        self.assertEqual((receipt["missing"], receipt["proposal_ids"]), (3, []))
        self.assertEqual((self.out / "proposals.jsonl").read_bytes(), b"")
        gaps = list(map(decode, (self.out / "missing_primitives.jsonl").read_bytes().splitlines()))
        self.assertEqual(sorted(x for r in gaps for x in r["missing"]),
                         ["etf_universe", "synthetic_spread", "synthetic_stop", "unregistered"])
        self.reject(variant(stop="other", window=0), variant(cash="other", band_mult_bps=0),
                    variant(feature="other", symbols=["SPY"]), variant(schema="crypto-rules/v5.2"))

    def test_explicit_requirements(self):
        proposals, gaps, ids = intake.screen(encode([card(requires=["new_indicator"]), variant(window=24)]))
        self.assertEqual(gaps[0]["missing"], ["new_indicator"])
        self.assertEqual(len(proposals), 1)
        self.assertEqual(ids, [identity(variant(window=24)["packet"])])
        self.reject(card(requires="new_indicator"), card(requires=["pullback_etf"]),
                    card(requires=["rule_20250911"]), card(rationale="September 11, 2025"),
                    card(rationale="as of 9/11/2025"))

    def test_costs_and_slots(self):
        self.assertEqual(len(intake.screen(encode(card()))[0]), 1)
        self.assertEqual(len(intake.screen(encode(etf()))[1]), 1)
        self.reject(card(turnover_year=31), card(turnover_year=-1), etf(turnover_year=61),
                    card(entry_cents=14999), etf(entry_cents=9999), card(entry_cents=45000),
                    card(gross_bps=229, net_bps_2x=149), card(net_bps_2x=151),
                    etf(gross_bps=20, net_bps_2x=0), card(turnover_year=True))
        rotation = variant(feature="momentum_rotation", symbols=list(v5_1.UNIVERSE),
                           top_k=2, band_mult_bps=0)
        other = dict(rotation, packet=dict(rotation["packet"], symbols=list(reversed(v5_1.UNIVERSE))))
        self.assertEqual(intake.screen(encode(other))[2], [identity(rotation["packet"])])
        self.reject([rotation, other], dict(rotation, entry_cents=22500),
                    dict(rotation, packet=dict(rotation["packet"], top_k=3)))

    def test_dates_and_evidence(self):
        for key in card():
            row = card()
            del row[key]
            self.reject(row)
        self.reject(card(as_of="2025-09-11"), card(as_of="2025-02-29"),
                    card(rationale="timestamp 2025-09-11T00:00:00Z"), card(rationale="2026/1/1"),
                    variant(feature="rule_20250911"), card(citations=[]), card(extra="ignored"))
        for url in ("", "file:///tmp/a", "https://", "https://a@b.org", "https://a b.org",
                    "https://example.org/2025%2D09%2D11", "https://example.org/20250912"):
            self.reject(card(citations=[url]))

    def test_iso_week_cutoff(self):
        self.reject(card(rationale="Reference 2025-W37-4 price action."),
                    card(citations=["https://example.org/2025%2DW37%2D4"]),
                    variant(feature="signal_2025w374"))

    def test_history(self):
        for feature in ("blend8_rv20", "overlay", "regime_decay", "pairs_spread_reversion",
                        "etf_rotation20", "crypto_donchian_55_20", "barbell_225_225",
                        "barbell_500_robustness", "ema20_50", "crypto_dip_mr", "pullback_etf",
                        "macro6_lowvol_60", "crypto_dual_30_90_mom"):
            with self.subTest(feature=feature), self.assertRaisesRegex(ValueError, "tested signature"):
                intake.screen(encode(variant(feature=feature)))
        self.reject(variant(feature="donchian_channel", window=55),
                    variant(feature="momentum_rotation", symbols=list(v5_1.UNIVERSE),
                            top_k=2, band_mult_bps=0, window=30))

    def test_batch16_and_17_signatures(self):
        for feature in ("joint_downside", "joint_downside_etf", "jointdownsideetf",
                        "joint_downside_60", "joint_downside_etf_60", "decorrelation",
                        "spy_decorrelation", "spydecorrelation", "crypto_spy_decorrelation_20",
                        "decorrelation20", "momentum20", "crypto_momentum_20"):
            for row in (variant(feature=feature), card(requires=[feature]),
                        etf(packet=dict(etf()["packet"], feature=feature))):
                with self.subTest(feature=feature, row=row), self.assertRaisesRegex(
                        ValueError, "^tested signature$"):
                    intake.screen(encode(row))
        for feature in ("momentum", "crypto_momentum"):
            with self.subTest(feature=feature), self.assertRaisesRegex(ValueError, "^tested signature$"):
                intake.screen(encode(variant(feature=feature, window=20)))
        with self.assertRaises(SystemExit):
            self.run_cli(encode([card(), variant(feature="spy_decorrelation")]))
        self.assertFalse(self.out.exists())

    def test_novel_neighbors_still_route(self):
        for row in (variant(feature="joint_downside_etf_61"), variant(feature="decorrelation_21"),
                    variant(feature="momentum21"), variant(feature="momentum", window=21),
                    variant(feature="momentum", window=20, timeframe="1h")):
            with self.subTest(row=row):
                proposals, gaps, ids = intake.screen(encode([row, card()]))
                self.assertEqual(len(proposals), 1)
                self.assertEqual(ids, [identity(card()["packet"])])
                self.assertEqual([g["missing"] for g in gaps], [[row["packet"]["feature"]]])

    def test_batch18_and_19_signatures(self):
        for batch, feature in ((18, "volcap_lowvol_plateau"),
                               (18, "crypto_55_20_volcap_macro6_lowvol_60"),
                               (19, "crypto_55_20_volcap_maker_limit"),
                               (19, "macro6_lowvol_60_crisis_vol_target")):
            self.assertIn(feature, intake.HISTORY[batch].split())
        for feature in ("volcap_lowvol_plateau", "crypto4416volcap", "crypto_66_24_volcap",
                        "macro6_lowvol_144", "crypto_55_20_volcap_macro6_lowvol_60",
                        "maker_crisis_alpha", "crypto_maker_limit", "crypto5520volcapmakerlimit",
                        "crisis_vol_target", "macro6_lowvol_60_crisis_vol_target"):
            for row in (variant(feature=feature), card(requires=[feature]),
                        etf(packet=dict(etf()["packet"], feature=feature))):
                with self.subTest(feature=feature), self.assertRaisesRegex(
                        ValueError, "^tested signature$"):
                    intake.screen(encode(row))
        proposals, gaps, _ = intake.screen(encode([
            card(), variant(feature="crypto_70_25_volcap"), variant(feature="macro6_lowvol_180")]))
        self.assertEqual(len(proposals), 1)
        self.assertEqual(sorted(g["missing"] for g in gaps),
                         [["crypto_70_25_volcap"], ["macro6_lowvol_180"]])

    def test_batch20_spy_scaled_combination(self):
        self.assertIn("spyscale_barbell_plateau", intake.HISTORY[20].split())
        for name in ("spy_scale_barbell_plateau", "barbell_500_spy_scale",
                     "crypto_volcap_lowvol_spyscale", "spyvolscaledmacro6lowvol60",
                     "crypto_55_20_volcap_spy_vol_scaled_macro6_lowvol_60",
                     "crypto5520volcapmacro6lowvol60spyscale"):
            for row in (variant(feature=name), card(requires=[name]),
                        etf(packet=dict(etf()["packet"], feature=name))):
                with self.subTest(name=name), self.assertRaisesRegex(ValueError, "^tested signature$"):
                    intake.screen(encode(row))
        proposals, gaps, _ = intake.screen(encode([card(), variant(feature="spyscale_dispersion")]))
        self.assertEqual(len(proposals), 1)
        self.assertEqual(gaps[0]["missing"], ["spyscale_dispersion"])

    def test_batch22_trailing_exit_and_switch_margin(self):
        for name in ("crypto_55_chandelier_volcap", "macro6_lowvol_hyst5",
                     "macro6_lowvol_hyst5_defensive_fallback"):
            self.assertIn(name, intake.HISTORY[22].split())
        for name in ("crypto55chandeliervolcap", "crypto_55_range_trail_volcap",
                     "macro6_lowvol_hyst_5", "macro6lowvolhysteresis5",
                     "macro6_lowvol_hyst5_fallback", "macro6lowvolhyst5defensivefallback",
                     "crypto_55_chandelier_volcap_macro6_lowvol_hyst5"):
            for row in (variant(feature=name), card(requires=[name]),
                        etf(packet=dict(etf()["packet"], feature=name))):
                with self.subTest(name=name), self.assertRaisesRegex(ValueError, "^tested signature$"):
                    intake.screen(encode(row))
        accepted, gaps, _ = intake.screen(encode([card(), variant(feature="chandelier_dispersion")]))
        self.assertEqual(len(accepted), 1)
        self.assertEqual(gaps[0]["missing"], ["chandelier_dispersion"])

    def test_batch23_gate_split_and_grid_aliases(self):
        for name in ("crypto_55_20_volcap_btcgate", "barbell500_invvol_bounded"):
            self.assertIn(name, intake.HISTORY[23].split())
        for name in ("crypto_55_20_volcap_btc_gate", "crypto5520volcapbtcgate",
                     "barbell500_inverse_vol_bounded", "btcgate_invvol",
                     "crypto_55_20_volcap_btcgate_macro6_lowvol_60",
                     "crypto_55_20_volcap_btcgate_barbell500_invvol_bounded",
                     *(f"crypto_55_20_volcap_btcgate_sma{n}" for n in (80, 90, 100, 110, 120)),
                     *(f"barbell500_invvol_bounded_{n}" for n in (16, 18, 20, 22, 24))):
            for row in (variant(feature=name), card(requires=[name]),
                        etf(packet=dict(etf()["packet"], feature=name))):
                with self.subTest(name=name), self.assertRaisesRegex(ValueError, "^tested signature$"):
                    intake.screen(encode(row))
        accepted, gaps, _ = intake.screen(encode([card(), variant(feature="invvol_dispersion")]))
        self.assertEqual(len(accepted), 1)
        self.assertEqual(gaps[0]["missing"], ["invvol_dispersion"])

    def test_batch24_throttle_and_threshold_aliases(self):
        self.assertIn("dd_throttle", intake.HISTORY[24].split())
        for name in ("dd_throttle", "drawdownthrottle", "sleeve_dd_throttle",
                     "sleeve_drawdown_throttle", "barbell500_dd_throttle",
                     "crypto_55_20_volcap_dd_throttle", "macro6_lowvol_60_dd_throttle",
                     "crypto_55_20_volcap_macro6_lowvol_60_dd_throttle",
                     *(f"dd_throttle_{n}bps" for n in (640, 720, 800, 880, 960))):
            for row in (variant(feature=name), card(requires=[name]),
                        etf(packet=dict(etf()["packet"], feature=name))):
                with self.subTest(name=name), self.assertRaisesRegex(ValueError, "^tested signature$"):
                    intake.screen(encode(row))
        accepted, gaps, _ = intake.screen(encode([card(), variant(feature="drawdown_dispersion")]))
        self.assertEqual(len(accepted), 1)
        self.assertEqual(gaps[0]["missing"], ["drawdown_dispersion"])

    def test_batch25_monthly_cross_and_control(self):
        self.assertIn("bond_equity_cross252_monthly", intake.HISTORY[25].split())
        for name in ("bond_equity_cross252_monthly", "bond_equity_cross_252",
                     "bondequitycross252monthly", "qqq_tlt_own_momentum_252_monthly",
                     "own_momentum252_monthly"):
            for row in (variant(feature=name), card(requires=[name]),
                        etf(packet=dict(etf()["packet"], feature=name))):
                with self.subTest(name=name), self.assertRaisesRegex(ValueError, "^tested signature$"):
                    intake.screen(encode(row))
        accepted, gaps, _ = intake.screen(encode([card(), variant(feature="bond_equity_cross126_monthly")]))
        self.assertEqual(len(accepted), 1)
        self.assertEqual(gaps[0]["missing"], ["bond_equity_cross126_monthly"])

    def test_strict_batch(self):
        raw = encode(card())
        self.reject([], [card(), card(rationale="A different story")], [etf(), etf()],
                    [variant(window=w) for w in range(4, 8)])
        for broken in (b"", raw * 4, raw + b"{}", raw + b"\xff", b" " * intake.LIMIT + raw,
                       raw.replace(b"15000", b"1.5e4"), raw.replace(b"15000", b"NaN"),
                       b'{"entry_cents":1,' + raw[1:]):
            with self.assertRaises(SystemExit):
                self.run_cli(broken)
            self.assertFalse(self.out.exists())


def synthetic_ledger(extra="", batches=None):
    """An invented status table, independent of published prose and results."""
    header = ("| Batch and source | Status | Decision for the next hypothesis |\n"
              "|---|---|---|\n")
    keys = intake.HISTORY if batches is None else batches
    rows = "".join(f"| [{k} · Prior](example) | active | Reference. |\n" for k in keys)
    return header + rows + extra


class Ledger(unittest.TestCase):
    def test_status_rows_only(self):
        rows = ("| [31 · `Sample_Rule`](one) | active | Compared with other_feature. |\n"
                "| [32A · Sample](two) | superseded | `second_2` and `third3`. |\n"
                "| [32B · Trial](three) | rejected | No specific ID. |\n")
        ledger = "Ignore `header_rule`.\n" + synthetic_ledger(rows, []) + "\n`footer_rule`"
        self.assertEqual(intake.parse_ledger(ledger), {
            "31": ("active", {"samplerule"}),
            "32A": ("superseded", {"second2", "third3"}),
            "32B": ("rejected", set()),
        })

    def test_status_and_order_do_not_reopen_a_rule(self):
        for status in ("active", "superseded", "rejected"):
            extra = f"| [31 · Sample](ref) | {status} | Tested `synthetic_rule`. |\n"
            for order in (list(intake.HISTORY), list(reversed(intake.HISTORY))):
                raw = synthetic_ledger(extra, order).encode()
                with patch.object(intake, "read", return_value=raw):
                    for row in (variant(feature="synthetic_rule"), variant(feature="syntheticrule"),
                                card(requires=["crypto_synthetic_rule"]),
                                etf(packet=dict(etf()["packet"], feature="synthetic_rule"))):
                        with self.assertRaisesRegex(ValueError, "^tested signature$"):
                            intake.screen(encode(row))
                    proposals, gaps, _ = intake.screen(encode([card(), variant(feature="synthetic_rule2")]))
                    self.assertEqual(len(proposals), 1)
                    self.assertEqual(gaps[0]["missing"], ["synthetic_rule2"])

    def test_missing_malformed_or_ambiguous_rows_block_the_window(self):
        row = "| [31 · Sample](ref) | rejected | `alpha` |\n"
        for doc in ("", synthetic_ledger(batches=[]), synthetic_ledger(batches=[3, 4]),
                    synthetic_ledger() + "\n" + synthetic_ledger(),
                    synthetic_ledger(row + row), synthetic_ledger(row.replace("31", "26B")),
                    synthetic_ledger(row.replace("rejected", "unknown")),
                    synthetic_ledger(row.replace("rejected", "")),
                    synthetic_ledger(row.replace("31", "03")),
                    synthetic_ledger(row.replace("alpha", "bad|column")),
                    synthetic_ledger(row.replace("`alpha`", "")),
                    synthetic_ledger().replace("---", "x", 1)):
            with self.subTest(doc=doc[-80:]), patch.object(intake, "read", return_value=doc.encode()):
                with self.assertRaises(ValueError):
                    intake.screen(encode(card()))

    def test_structured_title_and_comparator_prose_are_distinct(self):
        extra = ("| [33 · Flow_29](reference) | rejected | Compared to flow_30. |\n"
                 "| [34 · Flow30](reference) | active | Tracked separately. |\n"
                 "| [35 · Trend spread](reference) | active | Compared to flow_31. |\n")
        with patch.object(intake, "read", return_value=synthetic_ledger(extra).encode()):
            for name in ("flow29", "flow_30", "crypto_flow_29"):
                with self.assertRaisesRegex(ValueError, "^tested signature$"):
                    intake.screen(encode(variant(feature=name)))
            _, gaps, _ = intake.screen(encode(variant(feature="flow_31")))
            self.assertEqual(gaps[0]["missing"], ["flow_31"])

    def test_private_input_cannot_replace_the_ledger(self):
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder) / "synthetic"
            with patch.object(intake, "LEDGER", path):
                with self.assertRaises(OSError):
                    intake.screen(encode(card()))
                path.write_text(synthetic_ledger())
                self.assertEqual(len(intake.screen(encode(card()))[0]), 1)
                alias = path.with_name("link")
                alias.symlink_to(path)
                with patch.object(intake, "LEDGER", alias), self.assertRaises(OSError):
                    intake.screen(encode(card()))
                path.write_bytes(b"x" * ((1 << 20) + 1))
                with self.assertRaises(ValueError):
                    intake.screen(encode(card()))

    def test_evaluator_variant_names_are_existing_legs(self):
        with patch.object(intake, "read", return_value=synthetic_ledger().encode()):
            for name, window in (("macro6_120d", 120), ("macro6_lowvol_60", 120),
                                 ("volcap_55_20", 55), ("donchian_55_20", 55)):
                for row in (variant(feature=name, window=window), card(requires=[name]),
                            etf(packet=dict(etf()["packet"], feature=name, window=window))):
                    with self.subTest(name=name), self.assertRaisesRegex(ValueError, "^tested signature$"):
                        intake.screen(encode(row))
            _, gaps, _ = intake.screen(encode([variant(feature="volcap_56_20"),
                                                variant(feature="macro6_121d")]))
            self.assertEqual(sorted(g["missing"] for g in gaps), [["macro6_121d"], ["volcap_56_20"]])

    def test_batch_26b_variants_and_named_primitives(self):
        self.assertIn("cmf28", intake.HISTORY["26B"].split())
        with patch.object(intake, "read", return_value=synthetic_ledger().encode()):
            for name in ("cmf28", "cmf_28", "crypto_cmf28", "crypto_cmf_28",
                         "native_volume_cmf28", "crypto_chaikin_money_flow_28",
                         "crypto_cmf28_macro6_lowvol_60_invvol", "cmf28_fixed",
                         "cmf28_real_volume", "cmf28_native_volume"):
                for row in (variant(feature=name), card(requires=[name]),
                            variant(stop=name), variant(sizing=name), variant(cash=name),
                            etf(packet=dict(etf()["packet"], feature=name))):
                    with self.subTest(name=name), self.assertRaisesRegex(ValueError, "^tested signature$"):
                        intake.screen(encode(row))

    def test_window_aliases_leave_novel_neighbors_as_gaps(self):
        with patch.object(intake, "read", return_value=synthetic_ledger().encode()):
            for name in ("cmf", "chaikin_money_flow", "crypto_cmf", "native_volume_cmf"):
                for row in (variant(feature=name, window=28),
                            dict(variant(window=28), requires=[name])):
                    with self.assertRaisesRegex(ValueError, "^tested signature$"):
                        intake.screen(encode(row))
            for row in (variant(feature="cmf", window=27), variant(feature="cmf29"),
                        variant(feature="cmf", window=28, timeframe="1h"),
                        variant(feature="crypto_cmf28_dispersion")):
                proposals, gaps, _ = intake.screen(encode([row, card()]))
                self.assertEqual(len(proposals), 1)
                self.assertEqual(gaps[0]["missing"], [row["packet"]["feature"]])


if __name__ == "__main__":
    unittest.main()
