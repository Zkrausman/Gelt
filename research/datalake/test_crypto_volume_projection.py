"""Invented envelopes exercise native-source declarations, never real provider data."""
from fractions import Fraction as F
import os
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

from research.datalake import crypto_volume_projection as p
from research.factory.ledger import decode, digest, encode


def example(days=34, venue="coinbase"):
    start = p.END-days*p.DAY
    rows = [dict(ts=start+i*p.DAY, o="10", h="11", l="9", c="11", v=str(i+1))
            for i in range(days)]
    return dict(schema=p.SOURCE, venue=venue, timeframe="1d", volume_source="venue_native",
                volume_unit="base_asset", synthetic=False, imputed=False,
                holdout_materialized=False, start=start, end=p.END, bars={"BTC/USD": rows})


def command(module, *args, raw=b""):
    return subprocess.run([sys.executable, "-B", "-m", module, *args], input=raw,
                          env={"PATH": "/usr/bin:/bin", "PYTHONNOUSERSITE": "1"},
                          timeout=10, capture_output=True)


class Projection(unittest.TestCase):
    def setUp(self):
        tmp = TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name).resolve()
        self.out = self.root / "volume-fixture"
        self.raw = encode(example())
        self.pin = digest(self.raw)

    def reject(self, source, reason=None):
        raw = encode(source)
        with self.assertRaisesRegex(ValueError, reason or "."):
            p.project(raw, digest(raw), self.out)
        self.assertFalse(self.out.exists())

    def test_pinned_immutable_roundtrip(self):
        first = p.project(self.raw, self.pin, self.out)
        second = p.project(self.raw, self.pin, self.root / "volume-second")
        self.assertEqual(first, second)
        self.assertEqual(self.out.stat().st_mode & 0o7777, 0o700)
        files = {path.name: path.read_bytes() for path in self.out.iterdir()}
        self.assertEqual(len(files), 2)
        for name, raw in files.items():
            self.assertEqual(name, digest(raw)+".json")
            self.assertEqual((self.out/name).stat().st_mode & 0o7777, 0o600)
        manifest = decode(files[first+".json"])
        self.assertIs(manifest["holdout_materialized"], False)
        self.assertEqual(manifest["source_sha256"], self.pin)
        self.assertEqual(manifest["evidence"], "SUPPLIED_UNVERIFIED")
        with patch("os.listdir", side_effect=AssertionError("discovery")), \
                patch("os.scandir", side_effect=AssertionError("discovery")):
            self.assertEqual(p.load(self.out, first), example())
        with self.assertRaises(FileExistsError):
            p.project(self.raw, self.pin, self.out)
        with self.assertRaises(ValueError):
            p.project(self.raw, self.pin, self.out/"volume-nested")
        self.assertEqual(files, {path.name: path.read_bytes() for path in self.out.iterdir()})

    def test_reject_untrusted_origin(self):
        for key, bad in (("venue", "fake"), ("timeframe", "1h"), ("synthetic", True),
                         ("synthetic", 0), ("imputed", True), ("holdout_materialized", True),
                         ("volume_source", "interpolated"), ("volume_source", "synthetic"),
                         ("volume_unit", "quote_asset"), ("bars", {}), ("extra", False)):
            with self.subTest(key=key, value=bad):
                self.reject(dict(example(), **{key: bad}))
        source = example()
        del source["volume_source"]
        self.reject(source)
        source = example()
        source["bars"]["BTC/USD"][0]["imputed"] = True
        self.reject(source)

    def test_bad_volume_and_prices(self):
        for key, bad in (("v", None), ("v", "-1"), ("v", True), ("v", 0), ("v", "0.000"),
                         ("v", "1/2"), ("v", "NaN"), ("v", "1e4"), ("v", "1"*19),
                         ("o", "12"), ("l", "0"), ("h", "10"), ("c", "8")):
            source = example()
            source["bars"]["BTC/USD"][7][key] = bad
            with self.subTest(key=key, bad=bad):
                self.reject(source)
        source = example()
        row = source["bars"]["BTC/USD"][3]
        row["v"] = "0"
        self.reject(source, "explicit zero volume")
        del row["v"]
        self.reject(source, "absent volume")
        row["v"] = "0.000000000000000001"
        p.validate(source)
        self.assertEqual(p.numbers(row, row["ts"])[-1], F(1, 10**18))

    def test_no_gaps_even_at_edges_or_on_one_symbol(self):
        for i in (0, 10, -1):
            source = example()
            source["bars"]["ETH/USD"] = example()["bars"]["BTC/USD"]
            del source["bars"]["ETH/USD"][i]
            self.reject(source, "missing or extra bar")
        for ts in (p.END, p.END+p.DAY, p.END-p.DAY+1, p.END-2*p.DAY, True):
            source = example()
            source["bars"]["BTC/USD"][-1]["ts"] = ts
            self.reject(source)
        for start, end in ((p.END, p.END+p.DAY), (True, p.END), (1, p.END),
                           (p.END-p.DAY, p.END+1), (p.END, p.END)):
            self.reject(dict(example(), start=start, end=end))

    def test_bad_bytes_pin_and_size(self):
        for raw in (self.raw+b" ", b'{"v":1,"v":2}', b'{"v":1.2}', b'{"v":NaN}',
                    b"", b"[]", b"x"*(p.LIMIT+1)):
            with self.assertRaises(ValueError):
                p.project(raw, digest(raw), self.out)
        with self.assertRaisesRegex(ValueError, "source pin"):
            p.project(self.raw, "0"*64, self.out)
        self.assertFalse(self.out.exists())

    def test_path_boundaries(self):
        with patch("os.open", side_effect=AssertionError("opened restricted directory")):
            for name in ("gelt-datalake", "sealed-holdout-fixture", "trainval-coinbase-1d",
                         "trainval-alpaca-1d", "anything-catalog", ".."):
                with self.assertRaises(ValueError):
                    p.project(self.raw, self.pin, self.root/name/self.out.name)
        alias = self.root / "alias"
        alias.symlink_to(self.root)
        with self.assertRaises(OSError):
            p.project(self.raw, self.pin, alias/self.out.name)
        self.out.symlink_to(self.root)
        with self.assertRaises(FileExistsError):
            p.project(self.raw, self.pin, self.out)
        self.out.unlink()
        self.root.chmod(0o755)
        with self.assertRaises(ValueError):
            p.project(self.raw, self.pin, self.out)
        self.assertFalse(self.out.exists())

    def test_corrupt_or_unsafe_projection(self):
        pin = p.project(self.raw, self.pin, self.out)
        record = self.out/(pin+".json")
        with self.assertRaises(ValueError):
            p.load(self.out, "../anything")
        raw = record.read_bytes()
        record.chmod(0o644)
        with self.assertRaises(ValueError):
            p.load(self.out, pin)
        record.chmod(0o600)
        obj = self.out/(decode(raw)["objects"]["BTC/USD"]+".json")
        alias = self.root/"copy"
        os.link(obj, alias)
        with self.assertRaises(ValueError):
            p.load(self.out, pin)
        obj.unlink()
        obj.symlink_to(alias)
        with self.assertRaises(ValueError):
            p.load(self.out, pin)
        obj.unlink()
        alias.rename(obj)
        obj.write_bytes(obj.read_bytes().replace(b'"v":"1"', b'"v":"2"', 1))
        with self.assertRaisesRegex(ValueError, "digest"):
            p.load(self.out, pin)

    def test_rehashed_manifests_still_need_valid_evidence(self):
        pin = p.project(self.raw, self.pin, self.out)
        original = decode((self.out/(pin+".json")).read_bytes())
        for change in (dict(tier3_locked=1), dict(holdout_materialized=True),
                       dict(source=dict(original["source"], end=p.END+p.DAY)),
                       dict(source=dict(original["source"], imputed=True)),
                       dict(objects={"BTC/USD": "../secret"}), dict(days=True),
                       dict(source_sha256="0"*64)):
            altered = encode({**original, **change})
            key = digest(altered)
            target = self.out/(key+".json")
            target.touch(mode=0o600)
            target.write_bytes(altered)
            with self.assertRaises(ValueError):
                p.load(self.out, key)

    def test_rehashed_zero_volume_cannot_bypass_read_validation(self):
        pin = p.project(self.raw, self.pin, self.out)
        manifest = decode((self.out/(pin+".json")).read_bytes())
        source = example()
        rows = source["bars"]["BTC/USD"]
        rows[0]["v"] = "0"
        with p.directory(self.out) as fd:
            obj = p.write_object(fd, encode(dict(symbol="BTC/USD", bars=rows)))
            manifest.update(source_sha256=digest(encode(source)), objects={"BTC/USD": obj})
            forged = p.write_object(fd, encode(manifest))
        with self.assertRaisesRegex(ValueError, "explicit zero volume"):
            p.load(self.out, forged)

    def test_cli_refusal_and_offline_boundary(self):
        failed = command(p.__name__, "--source-sha256", self.pin, "--out", self.out, raw=b"private")
        self.assertEqual(failed.returncode, 1)
        self.assertIn(b"NOT_PROJECTED", failed.stderr)
        self.assertNotIn(str(self.root).encode(), failed.stderr)
        self.assertFalse(failed.stdout or self.out.exists())
        with self.assertRaises(PermissionError):
            p.offline("socket.connect", ())
