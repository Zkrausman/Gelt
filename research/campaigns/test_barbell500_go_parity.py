"""Compiled replay versus frozen Batch 9. No cache discovery or legacy crypto reads."""
from contextlib import ExitStack
from decimal import Decimal
from fractions import Fraction
import json
import os
from pathlib import Path
import stat
import subprocess
import tempfile
import unittest

from research.campaigns import batch9_barbell_500_trainval as frozen
from research.factory.ledger import decode, digest, encode, identity

b7, b8 = frozen.b7, frozen.b8
require = frozen.require
ROUTE = "ROUTE_SHADOW_ONLY"


# The older Batch 9 loader references longer objects. Only reuse its
# pure scoring functions, never its input loader or the old crypto roots.
CUTOFF = {
    "coinbase": ("ecfef6fe9bbc2fdce94339073b2fecd17b0f793f0cfc8cd4a1d1009f05754733", {
        "BTC/USD": "57ccef409a64235891e052459dbe2a8d82ab263555d9671b78d44fb3ff7f7a6a",
        "ETH/USD": "f3dd92cc859d4008c97677435c5578faeeaef6055b48781a026c225797e3992a"}),
    "alpaca": ("af5b81babbdb13bccfdcda77f7bae2de7fa53c7df53c89840736c44950baef07", {
        "BTC/USD": "95eae46296d94f13b502e3a7f0683f721620631582bba431aae44c74f5b8f9d8",
        "ETH/USD": "b75d587e3216ae5d890131bff4b8322424271389efb9c21df13a65748407e085"}),
}


PROVENANCE = {
    "coinbase": dict(feed="exchange", source="https://api.exchange.coinbase.com/products/{product}/candles"),
    "alpaca": dict(feed="us", source="https://data.alpaca.markets/v1beta3/crypto/us/bars"),
}


def private(root, name=None):
    info = root.stat() if name is None else (root / name).lstat()
    mode = stat.S_IFDIR | 0o700 if name is None else stat.S_IFREG | 0o600
    require(info.st_uid == os.geteuid() and info.st_mode == mode and
            (name is None or info.st_nlink == 1), "unsafe cache permissions")


def cutoff_header(root, venue):
    pin, objects = CUTOFF[venue]
    doc = decode(b8.p.read(root / "manifest.json", 1 << 20))
    m = doc["manifest"]
    frozen.verify(m, pin, False)
    require(set(doc) == {"manifest", "sha256"} and doc["sha256"] == pin and
            m["schema"] == "gelt.train-val-airlocked.v1" and m["venue"] == venue and
            m["source_manifest_sha256"] == b7.PINS[f"trainval-{venue}-1d"][0] and
            m["timeframe"] == "1d" and m["start"] == frozen.START and m["end"] == frozen.END and
            m["start_utc"] == "2023-03-05T00:00:00Z" and
            m["end_exclusive_utc"] == "2025-09-11T00:00:00Z" and
            m["counts"] == dict.fromkeys(b7.PAIR, 921) and m["trainval"] == objects,
            "unsafe manifest")
    b8.etf.inventory(root, {"manifest.json"} | {v + ".json" for v in objects.values()})
    return m


def pinned():
    with ExitStack() as stack:
        checked = {}
        for key in ("macro", *frozen.VENUES):
            name = b8.MACRO if key == "macro" else f"trainval-{key}-1d-pre20250911"
            root = stack.enter_context(b7.directory(b7.BASE / name))
            private(root)
            private(root, "manifest.json")
            if key == "macro":
                meta = b8.macro_header(root)
                frozen.verify(meta, b8.PIN, False)
                require(meta["end"] == frozen.END and
                        meta["end_exclusive_utc"] == "2025-09-11T00:00:00Z", "macro cutoff")
            else:
                meta = cutoff_header(root, key)
            for pin in meta["trainval"].values():
                private(root, pin + ".json")
            checked[key] = root, meta

        # All three headers, pins, inventories and modes must pass before
        # any bar read. The frozen parsers rehash the bytes they decode.
        verified = []
        for key, (root, meta) in checked.items():
            for pin in meta["trainval"].values():
                raw = b8.p.read(root / (pin + ".json"), 8 << 20)
                require(digest(raw) == pin, "payload")
                if key != "macro":
                    verified.append((key, raw))
        for key, raw in verified:
            require(decode(raw)["provenance"] == PROVENANCE[key], "crypto provenance")
        panels = {v: b7.crypto(*checked[v]) for v in frozen.VENUES}
        for panel in panels.values():
            require(set(panel) == set(b7.PAIR) and
                    all(tuple(r["ts"] for r in rows) == frozen.DATES for rows in panel.values()),
                    "cutoff calendar")
        return b8.macro(*checked["macro"]), panels


def fixture():
    days = [ts for ts in range(1609718400, frozen.END, frozen.DAY)
            if (ts // frozen.DAY + 3) % 7 < 5]
    macro = {s: [dict(ts=t, o="100", c="100") for t in days] for s in b8.FUNDS}
    spot = {s: [dict(ts=t, o="100", c="100") for t in frozen.DATES] for s in b7.PAIR}
    i = next(i for i, ts in enumerate(days) if ts >= frozen.START and i % 5 == 0)
    for s in ("GLD", "QQQ"):
        macro[s][i-1]["c"] = "110"
    macro["SPY"][i-1]["c"] = "900"
    macro["GLD"][i+1]["o"] = "50"
    macro["QQQ"][i+4]["c"] = "120"
    macro["QQQ"][i+10]["o"] = "117.125"
    for rows in spot.values():
        rows[55]["c"] = "105"
    spot["BTC/USD"][56]["c"] = "99"
    spot["BTC/USD"][57]["o"] = "70"
    spot["ETH/USD"][-3]["c"] = "120"
    spot["ETH/USD"][-1]["o"] = "125"
    return macro, spot


def tape(panel, source):
    times = [row["ts"] for row in next(iter(panel.values()))]
    require(all([row["ts"] for row in rows] == times for rows in panel.values()), "alignment")
    return encode(dict(tier3_locked=True, route=ROUTE, source=source, sessions=times,
                       bars={s: [[row["o"], row["c"]] for row in rows]
                             for s, rows in panel.items()}))


def expected(macro, spot, stress):
    slots = [frozen.sleeve(macro, 225, stress, False), frozen.sleeve(spot, 225, stress, True)]
    marks = [50+a+b for a, b in zip(slots[0][0], slots[1][0], strict=True)]
    audit = frozen.audit(marks)
    return dict(stress=stress, final_equity=marks[-1], max_dd=Fraction(audit["exact"]["max_dd"]),
                sides=[s[2] for s in slots], fees_usd=[s[3] for s in slots],
                switches=[sum(a != b for a, b in zip([None]+s[1], s[1])) for s in slots],
                hard=audit["hard"]["dates"], peak=audit["peak"]["dates"], dust=0)


def display(value):
    return frozen.decimal(int(value*frozen.SCALE))


class BarbellParity(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        tmp = tempfile.TemporaryDirectory()
        cls.addClassCleanup(tmp.cleanup)
        cls.binary = Path(tmp.name) / "gelt-shadow-fleet"
        # Direct discovery for private modules can bypass GOPROXY=off.
        env = dict(os.environ, GOENV="off", GONOPROXY="none", GOPRIVATE="",
                   GOFLAGS="-buildvcs=false", GOPROXY="off", GOSUMDB="off",
                   GOMAXPROCS="2", GOTOOLCHAIN="local")
        subprocess.run(["go", "build", "-p", "2", "-o", cls.binary, "./cmd/gelt-shadow-fleet"],
                       check=True, env=env, timeout=600)

    def compare(self, macro, spot, venue):
        with tempfile.TemporaryDirectory() as tmp:
            etf, crypto, out = (Path(tmp) / f"{s}.json" for s in ("etf", "crypto", "out"))
            for path, data in [(etf, tape(macro, "synthetic" if venue == "synthetic" else "macro")),
                               (crypto, tape(spot, venue))]:
                with os.fdopen(os.open(path, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600), "wb") as f:
                    f.write(data)
            cmd = [self.binary, "-op", "replay-barbell500", "-etf-tape", etf,
                   "-crypto-tape", crypto, "-out", out]
            receipt = subprocess.check_output(cmd, cwd=tmp, env={}, timeout=120)
            raw = out.read_bytes()
            self.assertEqual(json.loads(receipt), {"sha256": digest(raw)})
            self.assertEqual(stat.S_IMODE(out.stat().st_mode), 0o600)
            repeat = Path(tmp) / "repeat.json"
            self.assertEqual(subprocess.check_output(cmd[:-1] + [repeat], cwd=tmp, env={},
                                                     timeout=120), receipt)
            self.assertEqual(repeat.read_bytes(), raw)
            result = json.loads(raw, parse_float=Decimal)
            runs = result.pop("runs")
            self.assertEqual(result, dict(source=venue, tier3_locked=True, route=ROUTE,
                                          min_hold_sessions=1))
            for stress, got in zip((1, 2, 3), runs, strict=True):
                for key in ("final_equity", "max_dd"):
                    got[key] = Fraction(got[key])
                got["fees_usd"] = list(map(Fraction, got["fees_usd"]))
                want = expected(macro, spot, stress)
                self.assertEqual(got, want)
                print(venue, stress, display(got["final_equity"]), display(want["final_equity"]),
                      display(got["final_equity"]-want["final_equity"]), frozen.pct(got["max_dd"]),
                      frozen.pct(want["max_dd"]), got["sides"], got["switches"],
                      len(got["hard"]), len(got["peak"]), got["dust"])

    def test_synthetic(self):
        self.compare(*fixture(), "synthetic")

    def test_trainval(self):
        try:
            with b7.directory(b7.BASE):
                pass
        except FileNotFoundError:
            self.skipTest("no local Train+Val root")
        macro, panels = pinned()
        for venue, panel in panels.items():
            with self.subTest(venue=venue):
                self.compare(macro, panel, venue)

    def test_unpinned_or_overlapping_manifest_rejected_before_bars(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            private(root)
            for end in (frozen.END, frozen.END + frozen.DAY):
                meta = dict(venue="coinbase", start=frozen.START, end=end, holdout_materialized=False)
                path = root / "manifest.json"
                path.write_bytes(encode(dict(manifest=meta, sha256=identity(meta))))
                path.chmod(0o600)
                with self.assertRaisesRegex(ValueError, "pin"):
                    cutoff_header(root, "coinbase")
            path.chmod(0o640)
            with self.assertRaisesRegex(ValueError, "permissions"):
                private(root, path.name)
