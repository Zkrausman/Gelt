"""Synthetic wire contract for the offline barbell evaluator."""
from itertools import product
import unittest

from research.agent_discover import manifest_bridge as bridge
from research.factory.ledger import decode, digest


# Independent fixture, not generated from the implementation's allowlist.
CASES = (
    ("macro6_120d", "donchian_55_20", "fixed"),
    ("macro6_120d", "volcap_55_20", "fixed"),
    ("macro6_lowvol_60", "volcap_55_20", "fixed"),
    ("macro6_lowvol_60", "volcap_55_20", "invvol"),
    ("macro6_lowvol_60", "volcap_55_20", "spyscale"),
    ("macro6_trend200", "volcap_55_20", "fixed"),
    ("macro6_trend200", "volcap_55_20", "invvol"),
    ("macro6_skew252_monthly", "volcap_55_20", "fixed"),
    ("macro6_skew252_monthly", "volcap_55_20", "invvol"),
    ("macro6_120d", "volcap_55_20", "invvol"),
    ("macro6_120d", "donchian_55_20", "invvol"),
    ("macro6_120d", "volcap_55_20", "fixed_25bp"),
    ("macro6_lowvol_60", "volcap_55_20", "fixed_25bp"),
    ("macro6_monthmin_veto", "volcap_55_20", "fixed"),
    ("macro6_monthmin_veto", "volcap_55_20", "invvol"),
)


def request(index=0, **changes):
    etf, crypto, allocator = CASES[index]
    return dict({"candidate": f"reference-{index}", "etf_variant": etf,
                 "crypto_variant": crypto, "allocator": allocator,
                 "enforce_breaker": False}, **changes)


class Manifest(unittest.TestCase):
    def reject(self, *requests):
        for row in requests:
            with self.subTest(row=row), self.assertRaises(ValueError):
                bridge.emit(row)

    def test_exact_wire_bytes(self):
        expected = (
            b'{"allocator":"fixed","candidate":"reference-0","cost_multipliers":[1,2,3],'
            b'"crypto_variant":"donchian_55_20","enforce_breaker":false,'
            b'"etf_variant":"macro6_120d","hard_floor_usd":"425.00","peak_dd_pct":"0.15",'
            b'"schema":"gelt.barbell.candidate.v1","split":"trainval"}\n')
        self.assertEqual(bridge.emit(request()), expected)
        self.assertEqual(bridge.emit(dict(reversed(list(request().items())))), expected)
        self.assertEqual(bridge.emit(decode(expected)), expected)
        self.assertEqual(bridge.validate_manifest(decode(expected)), CASES[0])

    def test_entire_dispatch_product_and_both_modes(self):
        etfs, cryptos, allocators = map(set, zip(*CASES))
        for choice in product(sorted(etfs), sorted(cryptos), sorted(allocators)):
            for mode in (False, True):
                row = request(etf_variant=choice[0], crypto_variant=choice[1],
                              allocator=choice[2], enforce_breaker=mode)
                if choice not in CASES:
                    self.reject(row)
                    continue
                doc = decode(bridge.emit(row))
                self.assertIs(doc["enforce_breaker"], mode)
                self.assertEqual(bridge.validate_manifest(doc), choice)

    def test_missing_unknown_and_bad_types(self):
        complete = bridge.build_manifest(request())
        for key in complete:
            short = dict(complete)
            del short[key]
            with self.subTest(key=key), self.assertRaises(ValueError):
                bridge.validate_manifest(short)
            if key in request():
                self.reject(short)
            self.reject(dict(complete, **{key: None}))
        self.reject(None, [], {}, request(venue="alpaca"), request(Split="trainval"),
                    request(schema="gelt.barbell.candidate.v2"),
                    request(allocator=[]), request(etf_variant="macro6_120"),
                    request(crypto_variant="cmf28"), request(allocator="Fixed"),
                    request(route="ROUTE_SHADOW_ONLY"), request(tier3_locked=False))
        for bad in ("", " ", "\t", "\n", "bad\x00id", "\ud800", 1, False, {}):
            self.reject(request(candidate=bad))
        for bad in (0, 1, "true", "false", [], {}):
            self.reject(request(enforce_breaker=bad))
        for bad in ("TrainVal", "holdout", "train", "trainval ", "", 1, []):
            self.reject(request(split=bad))

    def test_decimal_equality_without_rounding(self):
        self.assertEqual(bridge.emit(request(hard_floor_usd="425", peak_dd_pct="0.150")),
                         bridge.emit(request()))
        for bad in ("", "NaN", "Infinity", "0", "-1", "1/2", " 425.00", "425.00 ",
                    "0425", "425.", "425.0_0", "425e0", "4.25E2", "+425", "４２５", "425.0\n",
                    "425." + "0" * 4096, "425.00000000000000000000000000000001",
                    "424.99999999999999999999999999999999", 425, True, [], {}):
            self.reject(request(hard_floor_usd=bad))
        for bad in ("15", ".15", "0.15%", "0.15000000000000000000000000000001",
                    "0.14999999999999999999999999999999", "0.15e9999", "15e-2", 15, False):
            self.reject(request(peak_dd_pct=bad))

    def test_exact_tiers_and_isolated_defaults(self):
        for costs in ([True, 2, 3], [1, False, 3], [1, 2, 2], [1, 3, 2], [1, 2],
                      [1, 2, 3, 4], ["1", 2, 3], [], "123", (1, 2, 3), {}):
            self.reject(request(cost_multipliers=costs))
        tiers = [1, 2, 3]
        doc = bridge.build_manifest(request(cost_multipliers=tiers))
        doc["cost_multipliers"].clear()
        self.assertEqual(tiers, [1, 2, 3])
        self.assertEqual(bridge.build_manifest(request())["cost_multipliers"], tiers)

    def test_optional_tape_identities(self):
        for key in ("etf_tape_sha256", "crypto_tape_sha256"):
            for invalid in ("", None, 0, [], "0"*63, "0"*65, "f"*64+"\n", "x"*64, "G"*64):
                self.reject(request(**{key: invalid}))
            pin = digest(key.encode())
            for spelling in (pin, pin.upper()):
                self.assertEqual(decode(bridge.emit(request(**{key: spelling})))[key], pin)
        row = request(3, etf_tape_sha256="a"*64, crypto_tape_sha256="b"*64)
        self.assertEqual(bridge.emit(decode(bridge.emit(row))), bridge.emit(row))

    def test_manifest_set_has_no_label_or_order_loophole(self):
        self.assertEqual(bridge.ALLOWED, frozenset(CASES))
        rows = [request(i) for i in range(len(CASES))]
        expected = {"barbell-" + digest(bridge.emit(row)) + ".json": bridge.emit(row)
                    for row in rows}
        self.assertEqual(bridge.manifest_files(rows), expected)
        self.assertEqual(list(bridge.manifest_files(rows[::-1])), sorted(expected))
        for invalid in ([], None, {}, rows + [request(6)], [request()] * 6, [request(), request()],
                        [request(), request(1, candidate="reference-0")],
                        [request(), request(candidate="other", enforce_breaker=True)],
                        [request(), request(candidate="other", etf_tape_sha256="a"*64)]):
            with self.subTest(invalid=invalid), self.assertRaises(ValueError):
                bridge.manifest_files(invalid)
