"""Only temporary invented series. Even the negative tests have no real lake path."""
from datetime import datetime, timezone
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from research.datalake import raw_volume_extract as raw
from research.factory.ledger import decode, digest, encode, identity


def stamp(ts):
    return datetime.fromtimestamp(ts, timezone.utc).strftime("%Y-%m-%dT00:00:00Z")


def private(path, data):
    path.touch(mode=0o600)
    path.write_bytes(data)


def install(root, venue, days=None):
    """Build a provider-shaped catalog. The crossing fixture needs no objects."""
    root.mkdir(mode=0o700)
    series = {}
    if days is None:
        days = (raw.END-raw.START)//raw.DAY
        (root/"objects").mkdir(mode=0o700)
    end = raw.START + days*raw.DAY
    for i, symbol in enumerate(raw.SYMBOLS[venue]):
        if end <= raw.END:
            rows = [dict(t=stamp(ts), o=10, h=12, l=9, c=11, v=i+1)
                    for ts in range(raw.START, end, raw.DAY)]
            data = encode(rows).replace(b'"v":1}', b'"v":1.25e-7}')
            pin = digest(data)
            private(root/"objects"/(pin+".json"), data)
        else:
            pin = identity(symbol)
        source, feed = raw.lake.PROVIDERS[venue]
        series[symbol+":1Day"] = dict(symbol=symbol, timeframe="1Day", source=source, feed=feed,
                                      minimum=stamp(raw.START), maximum=stamp(end-raw.DAY), count=days,
                                      start=stamp(raw.START), end=stamp(end), fetched_at=stamp(end),
                                      sha256=pin)
    return dict(schema_version=1, series=series)


def sign(root, meta):
    pin = identity(meta)
    private(root/"manifest.json", encode(dict(manifest=meta, sha256=pin)))
    return pin


class CutoffSelection(unittest.TestCase):
    def test_only_pinned_daily_partitions(self):
        base = Path("/home/zack/.local/share/gelt-datalake")
        self.assertEqual(raw.ROOTS, {
            "coinbase": base/"raw-coinbase-pre20250911",
            "alpaca": base/"raw-alpaca-pre20250911",
        })
        self.assertEqual(raw.PINS, {
            "coinbase": "85e5bc9135e4fb0325bf2ae5df27d304661faa949b3449a04e6e2d561c6f79e3",
            "alpaca": "d0f3b782efbc8e7f6339fe1b14430a57650cdb0c87beecfa4a2f0ada54cbbe34",
        })
        self.assertEqual((stamp(raw.START), stamp(raw.END), (raw.END-raw.START)//raw.DAY),
                         ("2023-03-05T00:00:00Z", "2025-09-11T00:00:00Z", 921))

    def test_mixed_roots_rejected_by_parser(self):
        for venue in raw.SYMBOLS:
            self.assertEqual(raw.selection(["--root", str(raw.ROOTS[venue])]), venue)
            with patch("sys.stderr"), self.assertRaises(SystemExit) as failure:
                raw.selection(["--root", str(raw.prior.BASE/("raw-"+venue))])
            self.assertEqual(failure.exception.code, 2)


class Custodian(unittest.TestCase):
    def setUp(self):
        self.enterContext(patch("socket.socket", side_effect=AssertionError("network")))
        self.home = Path(self.enterContext(tempfile.TemporaryDirectory())).resolve()
        self.root = self.home/"raw-alpaca"
        self.stage = self.home/"private"
        self.stage.mkdir(mode=0o700)
        self.enterContext(patch.object(raw, "STAGE", self.stage))
        self.enterContext(patch.object(raw, "ROOTS", {"alpaca": self.root}))
        self.enterContext(patch.object(raw, "PINS", {}))
        self.enterContext(patch.object(raw, "START", raw.END-34*raw.DAY))
        self.meta = install(self.root, "alpaca")
        self.first = self.meta["series"]["BTC/USD:1Day"]
        self.sign()

    def sign(self):
        raw.PINS["alpaca"] = sign(self.root, self.meta)

    def test_exact_project_and_reuse(self):
        source, receipt = raw.staged("alpaca")
        self.assertEqual(source["bars"]["BTC/USD"][0]["v"], "0.000000125")
        self.assertEqual(set(source["bars"]), {"BTC/USD", "ETH/USD"})
        self.assertIs(receipt["holdout_materialized"], False)
        self.assertEqual(receipt["envelope_sha256"], identity(source))
        folder, = self.stage.iterdir()
        content = {f.name: (f.read_bytes(), f.stat().st_ctime_ns) for f in folder.iterdir()}
        self.assertEqual(content[identity(source)+".json"][0], encode(source))
        self.assertTrue(all(f.stat().st_mode & 0o7777 == 0o600 for f in folder.iterdir()))
        self.assertEqual(raw.staged("alpaca"), (source, receipt))
        self.assertEqual(content, {f.name: (f.read_bytes(), f.stat().st_ctime_ns) for f in folder.iterdir()})
        (folder/(identity(source)+".json")).write_bytes(b"{}")
        with self.assertRaises(ValueError):
            raw.staged("alpaca")

    def test_no_object_access_before_full_preflight(self):
        entry = self.meta["series"]["ETH/USD:1Day"]
        original = dict(entry)
        real = os.open

        def guard(name, *args, **kwargs):
            self.assertNotEqual(name, "objects")
            return real(name, *args, **kwargs)

        for key, bad in (("maximum", stamp(raw.END)), ("end", stamp(raw.END+raw.DAY)),
                         ("start", stamp(raw.START-raw.DAY)), ("minimum", "unknown"),
                         ("count", 33), ("source", "synthetic"), ("feed", "wrong"),
                         ("sha256", "../other"), ("symbol", "SOL/USD"), ("timeframe", "1Hour")):
            entry.update(original)
            entry[key] = bad
            self.sign()
            with self.subTest(key=key), patch("os.open", side_effect=guard), self.assertRaises(ValueError):
                raw.staged("alpaca")
        del entry["maximum"]
        self.sign()
        with patch("os.open", side_effect=guard), self.assertRaises(ValueError):
            raw.extract("alpaca")
        self.assertFalse(list(self.stage.iterdir()))

    def test_exact_roster_and_private_directories(self):
        for directory in (self.root, self.root/"objects"):
            directory.chmod(0o750)
            with self.subTest(directory=directory.name), self.assertRaisesRegex(ValueError, "directory"):
                raw.extract("alpaca")
            directory.chmod(0o700)
        self.meta["series"]["SOL/USD:1Day"] = dict(self.first, symbol="SOL/USD")
        self.sign()
        with patch.object(raw, "series", side_effect=AssertionError("decoded payload")), \
                self.assertRaisesRegex(ValueError, "roster"):
            raw.extract("alpaca")

    def test_manifest_pin_then_object_digest(self):
        pin = raw.PINS["alpaca"]
        raw.PINS["alpaca"] = "0"*64
        with self.assertRaisesRegex(ValueError, "manifest"):
            raw.extract("alpaca")
        raw.PINS["alpaca"] = pin
        file = self.root/"objects"/(self.first["sha256"]+".json")
        file.write_bytes(b"broken")
        with self.assertRaisesRegex(ValueError, "checksum"):
            raw.extract("alpaca")

    def test_object_integrity_beyond_hash(self):
        file = self.root/"objects"/(self.first["sha256"]+".json")
        valid = file.read_bytes()
        for old, bad in ((b'1.25e-7', b'0'), (b'1.25e-7', b'-1'), (b'1.25e-7', b'null'),
                         (b'1.25e-7', b'true'), (b'1.25e-7', b'1e999999'),
                         (b'"v":', b'"v":1,"v":'), (b'"v":', b'"imputed":'),
                         (b'"h":12', b'"h":10'),
                         (stamp(raw.START).encode(), stamp(raw.START+raw.DAY).encode())):
            data = valid.replace(old, bad, 1)
            self.assertNotEqual(data, valid)
            self.first["sha256"] = digest(data)
            private(file.with_name(digest(data)+".json"), data)
            self.sign()
            with self.subTest(bad=bad), self.assertRaises(ValueError):
                raw.extract("alpaca")

    def test_restricted_paths_and_links(self):
        for bad in ("Sealed-Holdout-invented", ".."):
            with patch("os.open", side_effect=AssertionError("opened path")), self.assertRaises(ValueError):
                with raw.root_fd(self.home/bad/"synthetic"):
                    self.fail("restricted")
        obj = self.root/"objects"/(self.first["sha256"]+".json")
        obj.chmod(0o644)
        with self.assertRaises(ValueError):
            raw.extract("alpaca")
        obj.chmod(0o600)
        os.link(obj, self.home/"alias")
        with self.assertRaises(ValueError):
            raw.extract("alpaca")
        obj.unlink()
        obj.symlink_to(self.home/"alias")
        with self.assertRaises(ValueError):
            raw.extract("alpaca")
        objects = self.root/"objects"
        objects.rename(self.root/"original")
        objects.symlink_to(self.root/"original")
        with self.assertRaises(OSError):
            raw.extract("alpaca")
