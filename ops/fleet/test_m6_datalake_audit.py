"""Invented M6 ETF sessions in private temporary directories only."""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from ops.fleet import m6_datalake_audit as audit


BILLS = "trainval-tbill-etf-2-1d"
SECTORS = "trainval-gics11-etf-16-1d"
END = 1757548800
DATES = [END - 86400 * n for n in range(1288, 0, -1)]
SYMBOLS = "BIL GLD IEF SPY TLT XLB XLC XLE XLF XLI XLK XLP XLRE XLU XLV XLY".split()


def encode(value):
    return json.dumps(value, sort_keys=True, separators=(",", ":")).encode()


def digest(raw):
    return hashlib.sha256(raw).hexdigest()


def write(path, raw):
    path.write_bytes(raw)
    path.chmod(0o600)


def seal(folder, manifest):
    envelope = dict(manifest=manifest, sha256=digest(encode(manifest)))
    write(folder / "manifest.json", json.dumps(envelope, indent=1).encode())


def publish(folder, manifest, symbol, raw):
    pins = manifest["trainval"]
    if symbol in pins:
        (folder / (pins[symbol] + ".json")).unlink()
    pins[symbol] = digest(raw)
    write(folder / (pins[symbol] + ".json"), raw)


def dataset(folder, feed="iex"):
    folder.mkdir(mode=0o700)
    bills = folder.name == BILLS
    origin = dict(feed=feed, adjustment="all", timeframe="1d", splits=True, dividends=True, total_return=True)
    manifest = dict(schema="gelt.tbill-etf-train-val.v1" if bills else "gelt.gics11-etf-train-val.v1",
                    symbols=["BIL", "SGOV"] if bills else SYMBOLS, sessions=DATES, total_common_sessions=1288,
                    end=END, holdout_materialized=False, timeframe="1d", provenance=origin, trainval={})
    bars = [dict(ts=t, o="2", h="3", l="1", c="2") for t in DATES]
    for symbol in manifest["symbols"]:
        publish(folder, manifest, symbol, encode(dict(symbol=symbol, provenance=origin, bars=bars)))
    seal(folder, manifest)
    return manifest


class AuditTest(unittest.TestCase):
    def setUp(self):
        self.tmp = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.lake = self.tmp / "private-lake"
        self.lake.mkdir(mode=0o700)
        self.folder = self.lake / BILLS
        self.header = self.folder / "manifest.json"

    def cli(self, status, *args):
        run = subprocess.run([sys.executable, "-IS", audit.__file__, *args], cwd=self.tmp,
                             env={}, capture_output=True, timeout=2)
        self.assertEqual(run.returncode, status, run.stderr)
        self.assertEqual(run.stderr, b"")
        self.assertNotIn(str(self.tmp).encode(), run.stdout)
        result = json.loads(run.stdout)
        self.assertEqual(run.stdout, encode(result) + b"\n")
        self.assertIs(result["tier3_locked"], True)
        self.assertIs(result["healthy"], status == 0)
        return result

    def refused(self, code):
        report = audit.audit(self.lake)
        self.assertIs(report["healthy"], False)
        self.assertEqual(report["datasets"][BILLS]["error"], code)

    def test_cli_and_unrecognized_siblings(self):
        extra = self.lake / "SEALED-HOLDOUT-synthetic"
        extra.mkdir(mode=0o700)
        (self.lake / "unrelated").symlink_to(extra)
        self.assertEqual(self.cli(1, "--lake-dir", self.lake)["error"], "NO_M6_DATASET")
        dataset(self.folder)
        original_open, original_stat = os.open, os.stat

        def guard(fn):
            def checked(name, *args, **kwargs):
                self.assertNotIn(str(name), (extra.name, "unrelated"))
                return fn(name, *args, **kwargs)
            return checked

        with patch.object(os, "open", guard(original_open)), patch.object(os, "stat", guard(original_stat)):
            result = audit.audit(self.lake)
        self.assertEqual(result, self.cli(0, "--lake-dir", self.lake))
        self.assertEqual(set(result["datasets"]), {BILLS})
        self.assertEqual(result["datasets"][BILLS], dict(healthy=True, checks=[
            "private_directory", "manifest_digest", "pre_cutoff_manifest", "private_files",
            "bar_digests", "single_feed", "aligned_1288_pre_cutoff"]))

    def test_different_feeds_across_valid_datasets_and_bad_second(self):
        sectors = self.lake / SECTORS
        dataset(sectors, "sip")
        self.assertTrue(audit.audit(self.lake)["healthy"])
        dataset(self.folder)
        report = audit.audit(self.lake)
        self.assertTrue(report["healthy"])
        self.assertEqual(set(report["datasets"]), {BILLS, SECTORS})
        (sectors / "manifest.json").chmod(0o640)
        results = self.cli(1, "--lake-dir", self.lake)["datasets"]
        self.assertTrue(results[BILLS]["healthy"])
        self.assertEqual(results[SECTORS]["error"], "PERMISSIONS_REFUSED")

    def test_holdout_and_argument_refusal_before_open(self):
        path = self.tmp / "sEaLed-HoLdOuT-fake" / "lake"
        with patch.object(os, "open", side_effect=AssertionError("opened restricted input")), \
                patch.object(os, "stat", side_effect=AssertionError("inspected restricted input")):
            self.assertEqual(audit.audit(path)["error"], "HOLDOUT_PATH_REFUSED")
        self.assertEqual(self.cli(1, "--lake-dir", path)["error"], "HOLDOUT_PATH_REFUSED")
        self.assertEqual(self.cli(1, "--private", self.lake)["error"], "INVALID_ARGUMENTS")
        self.assertEqual(audit.audit(self.lake / "..")["error"], "PATH_REFUSED")

    def test_permissions_and_regular_files(self):
        m = dataset(self.folder)
        bar = self.folder / (m["trainval"]["BIL"] + ".json")
        self.lake.chmod(0o750)
        self.assertEqual(audit.audit(self.lake)["error"], "PERMISSIONS_REFUSED")
        self.lake.chmod(0o700)
        for path, mode in ((self.folder, 0o701), (self.header, 0o644), (bar, 0o660), (bar, 0o700)):
            with self.subTest(mode=mode):
                path.chmod(mode)
                self.refused("PERMISSIONS_REFUSED")
                path.chmod(0o700 if path == self.folder else 0o600)
        os.link(bar, self.tmp / "another-name")
        self.refused("FILE_REFUSED")
        bar.unlink()
        os.mkfifo(bar, 0o600)
        self.refused("PERMISSIONS_REFUSED")

    def test_symlinks_at_each_level(self):
        m = dataset(self.folder)
        alias = self.tmp / "alias"
        alias.symlink_to(self.tmp, target_is_directory=True)
        self.assertEqual(audit.audit(alias / self.lake.name)["error"], "SYMLINK_REFUSED")
        for path in (self.lake, self.folder, self.header, self.folder / (m["trainval"]["BIL"] + ".json")):
            with self.subTest(name=path.name):
                target = path.rename(self.tmp / "target")
                path.symlink_to(target)
                result = audit.audit(self.lake)
                self.assertFalse(result["healthy"])
                self.assertEqual((result if path == self.lake else result["datasets"][BILLS])["error"],
                                 "SYMLINK_REFUSED")
                path.unlink()
                target.rename(path)
        (self.lake / SECTORS).symlink_to("SEALED-HOLDOUT-mock")
        result = audit.audit(self.lake)
        self.assertFalse(result["healthy"])
        self.assertEqual(result["datasets"][SECTORS]["error"], "HOLDOUT_PATH_REFUSED")

    def test_manifest_identity_digest_and_cutoff(self):
        m = dataset(self.folder)
        raw = self.header.read_bytes()
        write(self.header, raw.replace(b'"iex"', b'"sip"'))
        self.refused("MANIFEST_DIGEST_MISMATCH")
        for changes, code in (
            (dict(holdout_materialized=True), "CUTOFF_REFUSED"),
            (dict(holdout_materialized=0), "CUTOFF_REFUSED"),
            (dict(end=END + 86400), "CUTOFF_REFUSED"),
            (dict(schema="gelt.gics11-etf-train-val.v1"), "WRONG_UNIVERSE"),
            (dict(total_common_sessions=1287), "INVALID_MANIFEST"),
            (dict(sessions=DATES[:-1]), "INVALID_MANIFEST"),
            (dict(sessions=DATES[:-1] + [END]), "INVALID_MANIFEST"),
            (dict(sessions=DATES[:-1] + [DATES[-2]]), "INVALID_MANIFEST"),
            (dict(provenance=dict(m["provenance"], feed="unknown")), "INVALID_MANIFEST"),
            (dict(trainval=dict(m["trainval"], BIL="../private")), "INVALID_MANIFEST"),
            (dict(calendar_sha256="bad"), "INVALID_MANIFEST"),
            (dict(end_exclusive_utc="2025-09-12T00:00:00Z"), "INVALID_MANIFEST"),
            (dict(holdout_end=END), "INVALID_MANIFEST"),
            (dict(validation_utc="2024-05-29T00:00:00Z"), "INVALID_MANIFEST"),
        ):
            with self.subTest(key=next(iter(changes))):
                seal(self.folder, dict(m, **changes))
                self.refused(code)

        enriched = dict(
            m,
            calendar_sha256="a" * 64,
            start_utc=audit.gate._utc(DATES[0]),
            end_exclusive_utc=audit.gate._utc(END),
            validation=DATES[100],
            validation_utc=audit.gate._utc(DATES[100]),
            holdout_end=END + 86400,
        )
        seal(self.folder, enriched)
        report = audit.audit(self.lake)
        self.assertIs(report["healthy"], True)
        self.assertIs(report["datasets"][BILLS]["healthy"], True)

    def test_recheck_earlier_files_after_last_symbol(self):
        dataset(self.folder)
        original = audit.gate._series

        def change_manifest(payload, symbol, manifest):
            original(payload, symbol, manifest)
            if symbol == "SGOV":
                self.header.chmod(0o644)

        with patch.object(audit.gate, "_series", change_manifest):
            self.refused("INPUT_CHANGED")

    def test_corrupt_and_rehashed_bar_payloads(self):
        m = dataset(self.folder)
        path = self.folder / (m["trainval"]["SGOV"] + ".json")
        raw = path.read_bytes()
        write(path, raw + b" ")
        self.refused("BAR_DIGEST_MISMATCH")
        payload = json.loads(raw)
        bars = payload["bars"]
        for candidate, code in (
            (raw + b" ", "NONCANONICAL_BARS"),
            (raw.replace(b'"iex"', b'"sip"'), "FEED_REFUSED"),
            (encode(dict(payload, bars=bars[:-1])), "INVALID_SERIES"),
            (encode(dict(payload, bars=bars[::-1])), "INVALID_SERIES"),
            (encode(dict(payload, bars=bars[:-1] + [dict(bars[-1], ts=END)])), "INVALID_SERIES"),
            (encode(dict(payload, bars=[dict(bars[0], ts=END + 86400)] + bars[1:])), "INVALID_SERIES"),
        ):
            with self.subTest(code=code):
                publish(self.folder, m, "SGOV", candidate)
                seal(self.folder, m)
                self.refused(code)

    def test_inventory_and_sanitized_errors(self):
        dataset(self.folder)
        private = "private-unexpected-value"
        extra = self.folder / private
        write(extra, b"{}")
        self.refused("INVENTORY_MISMATCH")
        extra.unlink()
        write(self.header, b"x" * (audit.LIMIT + 1))
        self.refused("FILE_REFUSED")
        write(self.header, b'{"manifest":{},"manifest":{}}')
        self.refused("INVALID_JSON")
        write(self.header, private.encode())
        report = self.cli(1, "--lake-dir", self.lake)
        self.assertNotIn(private, json.dumps(report))
        self.assertEqual(report["datasets"][BILLS]["error"], "INVALID_JSON")


if __name__ == "__main__":
    unittest.main()
