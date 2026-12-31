"""Synthetic declarations only. Never discover a data directory or contact a provider."""
from copy import deepcopy
import json
import os
from pathlib import Path
import socket
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from research.datalake import pit_equity_registry as registry


UNPROVEN = "SURVIVORSHIP_BIAS_UNPROVEN"


def watchlist():
    return dict(mode="forward_shadow_only", historical_backtest_allowed=False, tier3_locked=True,
                as_of_utc="2026-01-02T13:01:00.000002Z", watchlist=[
                    dict(symbol="XYZ", enrolled_at="2026-01-02T13:01:00.000001Z",
                         fractional_eligible=True, liquid_us_equity=True),
                    dict(symbol="ZZZ.B", enrolled_at="2026-01-02T13:01:00.000002Z",
                         fractional_eligible=False, liquid_us_equity=True),
                ])


def ledger():
    def span(left, right, known):
        return dict(symbol="XYZ", index="TEST", effective_from=left,
                    effective_to=right, known_at_utc=known)

    return dict(mode="historical_backtest", historical_backtest_allowed=True, tier3_locked=True,
                symbol="XYZ", index="TEST", delisted_tickers_covered=True,
                delisting_return_policy="require_delisting_return",
                as_of_utc="2025-09-10T23:59:59.999999Z", start="2025-09-06", end="2025-09-10",
                membership_intervals=[
                    span("2025-09-06", "2025-09-07", "2025-09-05T23:59:59.999999Z"),
                    span("2025-09-08", "2025-09-10", "2025-09-08T00:00:00Z"),
                ])


BAD_TIMES = (None, True, 0, "2025-01-01", "2025-01-01 00:00:00Z", "2025-01-01T00:00:00",
             "2025-01-01T00:00:00+00:00", "2025-01-01T00:00:00-05:00", "2025-02-29T00:00:00Z",
             "2025-01-01T24:00:00Z", "2025-01-01T00:60:00Z", "2025-01-01T00:00:60Z",
             "2025-01-01T00:00:00.0000001Z", "2025-01-01T00:00:00z")


class RegistryTest(unittest.TestCase):
    def setUp(self):
        for name in ("socket", "getaddrinfo", "create_connection"):
            self.enterContext(patch.object(socket, name, side_effect=AssertionError("offline")))

    def invalid(self, m):
        with self.assertRaises(ValueError):
            registry.validate_manifest(m)

    def unproven(self, m):
        with self.assertRaisesRegex(ValueError, "^" + UNPROVEN + "$"):
            registry.validate_manifest(m)

    def test_watchlist_is_forward_only(self):
        m = watchlist()
        self.assertEqual(registry.validate_manifest(m), dict(
            mode="forward_shadow_only", historical_backtest_allowed=False,
            tier3_locked=True, symbols=2, fractional_eligible=1))
        self.assertEqual(m, watchlist())
        self.unproven(dict(m, historical_backtest_allowed=True))
        for key, value in (("watchlist", []), ("watchlist", [None]), ("watchlist", {}),
                           ("mode", "live"), ("tier3_locked", False), ("tier3_locked", 1),
                           ("historical_backtest_allowed", 0), ("membership_intervals", [])):
            with self.subTest(key=key, value=value):
                self.invalid(dict(m, **{key: value}))
        for key in m:
            self.invalid({k: v for k, v in m.items() if k != key})

    def test_unique_equity_tickers_and_explicit_flags(self):
        for symbol in ("XYZ", "xyz", "XyZ", " XYZ", "XYZ\n", "ΧYZ", "XYZ..A", "A/B", "1", "", None):
            m = watchlist()
            m["watchlist"][1]["symbol"] = symbol
            with self.subTest(symbol=symbol):
                self.invalid(m)
        for key in watchlist()["watchlist"][0]:
            m = watchlist()
            del m["watchlist"][0][key]
            self.invalid(m)
        for key, value in (("fractional_eligible", 1), ("fractional_eligible", "true"),
                           ("fractional_eligible", None), ("liquid_us_equity", False),
                           ("liquid_us_equity", 1), ("historical_backtest_allowed", True)):
            m = watchlist()
            m["watchlist"][1][key] = value
            self.invalid(m)

    def test_enrollment_clock(self):
        for stamp in BAD_TIMES + ("2026-01-02T13:01:00.000003Z",):
            m = watchlist()
            m["watchlist"][0]["enrolled_at"] = stamp
            with self.subTest(stamp=stamp):
                self.invalid(m)
        for stamp in BAD_TIMES:
            self.invalid(dict(watchlist(), as_of_utc=stamp))

    def test_inclusive_days_and_last_pre_cutoff_microsecond(self):
        m = ledger()
        self.assertEqual(registry.validate_manifest(m), dict(
            mode="historical_backtest", historical_backtest_allowed=True,
            tier3_locked=True, intervals=2))
        self.assertEqual(m, ledger())
        m["start"] = m["end"]
        m["membership_intervals"] = [dict(m["membership_intervals"][1], effective_from=m["end"])]
        m["as_of_utc"] = "2025-09-10T00:00:00Z"
        self.assertIs(registry.validate_manifest(m)["historical_backtest_allowed"], True)
        self.unproven(dict(m, as_of_utc="2025-09-09T23:59:59.999999Z"))

    def test_all_historical_evidence_required(self):
        m = ledger()
        for key in m:
            with self.subTest(missing=key):
                self.unproven({k: v for k, v in m.items() if k != key})
        for key in m["membership_intervals"][0]:
            changed = deepcopy(m)
            del changed["membership_intervals"][0][key]
            self.unproven(changed)
        for key, value in (
            ("tier3_locked", False), ("tier3_locked", 1), ("historical_backtest_allowed", 1),
            ("historical_backtest_allowed", False), ("delisted_tickers_covered", False),
            ("delisted_tickers_covered", 1), ("delisted_tickers_covered", "yes"),
            ("delisting_return_policy", ""), ("delisting_return_policy", " "),
            ("delisting_return_policy", "drop_delisted"), ("delisting_return_policy", True),
            ("watchlist", []), ("symbol", "xyz"), ("index", ""), ("mode", "forward_shadow_only"),
            ("membership_intervals", []), ("membership_intervals", [False]),
            ("membership_intervals", m["membership_intervals"][::-1]),
            ("start", "2025-09-09"), ("end", "2025-09-05"), ("end", "2025-09-11"),
            ("as_of_utc", "2025-09-11T00:00:00Z"), ("as_of_utc", "2025-09-12T00:00:00Z"),
        ):
            with self.subTest(key=key, value=value):
                self.unproven(dict(m, **{key: value}))

    def test_gaps_overlap_order_identity_and_lookahead(self):
        for i, changes in (
            (0, dict(effective_from="2025-09-07")),  # missing first day
            (1, dict(effective_to="2025-09-09")),    # missing last day
            (0, dict(effective_to="2025-09-06")),    # interior gap
            (0, dict(effective_to="2025-09-08")),    # shared inclusive endpoint
            (0, dict(effective_to="2025-09-05")),
            (0, dict(effective_from="2025-9-06")), (0, dict(effective_from="2025-02-29")),
            (1, dict(effective_to="2025-09-11")), (1, dict(effective_to=None)),
            (0, dict(symbol="ABC")), (1, dict(index="OTHER")), (1, dict(extra=True)),
            (1, dict(known_at_utc="2025-09-08T00:00:00.000001Z")),
            (1, dict(known_at_utc="2025-09-11T00:00:00Z")),
        ):
            m = ledger()
            m["membership_intervals"][i].update(changes)
            with self.subTest(i=i, changes=changes):
                self.unproven(m)
        # A span extending beyond as-of is invalid even if the requested window fits.
        self.unproven(dict(ledger(), end="2025-09-09", as_of_utc="2025-09-09T23:59:59.999999Z"))
        for stamp in BAD_TIMES:
            m = ledger()
            self.unproven(dict(m, as_of_utc=stamp))
            m["membership_intervals"][0]["known_at_utc"] = stamp
            self.unproven(m)


class FileTest(unittest.TestCase):
    def setUp(self):
        self.root = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.path = self.root / "private-registry.json"
        self.raw = json.dumps(watchlist()).encode()
        self.path.write_bytes(self.raw)

    def cli(self, status, *args):
        run = subprocess.run([sys.executable, "-B", "-m", "research.datalake.pit_equity_registry",
                              "check", "--manifest", str(self.path), *args],
                             capture_output=True, text=True, timeout=3, check=False)
        self.assertEqual(run.returncode, status, run.stderr)
        self.assertEqual(run.stderr, "")
        self.assertNotIn(str(self.path), run.stdout)
        self.assertNotIn("XYZ", run.stdout)
        return json.loads(run.stdout)

    def test_cli(self):
        self.assertEqual(self.cli(0), registry.validate_manifest(watchlist()))
        self.path.write_text(json.dumps(ledger()), encoding="utf-8")
        self.assertEqual(self.cli(0), registry.validate_manifest(ledger()))
        self.path.write_text(json.dumps(dict(ledger(), delisted_tickers_covered=False)), encoding="utf-8")
        denied = dict(error=UNPROVEN, tier3_locked=True, historical_backtest_allowed=False)
        self.assertEqual(self.cli(2), denied)
        self.path.write_bytes(b'{"private":')
        denied["error"] = "INVALID_REGISTRY"
        self.assertEqual(self.cli(2), denied)
        self.assertEqual(self.cli(2, "--manifest", "extra"), denied)

    def test_regular_bounded_strict_json(self):
        size = 1 << 20
        self.path.write_bytes(self.raw.ljust(size))
        self.assertEqual(registry.check(self.path), registry.validate_manifest(watchlist()))
        duplicate = self.raw.replace(b'"symbol":', b'"symbol":"FAKE","symbol":', 1)
        for raw in (b"", b"\xff", b"[]", b"NaN", duplicate, self.raw + b"{}", self.raw.ljust(size+1)):
            self.path.write_bytes(raw)
            with self.assertRaises(ValueError):
                registry.check(self.path)

    def test_no_data_lake_or_sealed_paths(self):
        for name in ("gelt-datalake", "SEALED-HOLDOUT-test"):
            with self.subTest(name=name), patch.object(os, "open", side_effect=AssertionError("I/O")):
                with self.assertRaises(ValueError):
                    registry.check(self.root / name / "manifest.json")

    def test_reject_links_traversal_and_special_files(self):
        leaf = self.root / "link"
        leaf.symlink_to(self.path)
        parent = self.root / "alias"
        parent.symlink_to(self.root, target_is_directory=True)
        fifo = self.root / "pipe"
        os.mkfifo(fifo)
        for path in (leaf, parent / self.path.name, self.root / ".." / self.root.name / self.path.name,
                     fifo, self.root, self.root / "missing"):
            with self.subTest(path=path), self.assertRaises((ValueError, OSError)):
                registry.check(path)
        (self.root / "hardlink").hardlink_to(self.path)
        with self.assertRaises(ValueError):
            registry.check(self.path)


if __name__ == "__main__":
    unittest.main()
