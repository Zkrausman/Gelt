"""Only invented candles, local consumer boundaries and temporary directories."""
from contextlib import redirect_stderr, redirect_stdout
from datetime import datetime, timezone
from io import StringIO
from pathlib import Path
import json
import socket
import tempfile
import unittest
from unittest.mock import patch

from research.agent_discover import researcher
from research.datalake import lake
from research.factory import __main__ as factory, custodian, projection
from research.factory.ledger import decode, digest, encode, identity
from research.factory.projection import DAY
from research.intake.v5_1 import UNIVERSE

START = 1577836800
DAYS = 53


def stamp(ts):
    return lake.stamp(datetime.fromtimestamp(ts, timezone.utc))


def source(root, venue="coinbase", frame="1d", offset=0, mutate=None, days=DAYS, price_at=None):
    step = projection.STEP[frame]
    entries = {}
    for i, symbol in enumerate(UNIVERSE):
        rows = []
        for ts in range(START + offset*DAY, START + days*DAY, step):
            day = (ts - START)//DAY
            value = price_at(i, day) if price_at else 100 + i + day
            rows.append(dict(t=stamp(ts), o=value, h=value+1, l=value-1, c=value, v=0))
        if mutate and not i:
            mutate(rows)
        period = custodian.FRAMES[frame]
        entries[symbol + ":" + period] = lake.store(
            root, rows, symbol=symbol, timeframe=period, source="fixture:" + venue,
            feed="synthetic", start=stamp(START + offset*DAY), end=stamp(START + days*DAY),
            fetched_at=stamp(START + days*DAY))
    parent = dict(schema_version=1, synthetic=True, series=entries)
    pin = identity(parent)
    lake.write(root / "manifest.json", lake.encode(dict(manifest=parent, sha256=pin)))
    return pin


class Custodian(unittest.TestCase):
    def setUp(self):
        for name in ("socket", "create_connection", "getaddrinfo"):
            self.enterContext(patch.object(socket, name, side_effect=AssertionError("offline")))
        self.root = Path(self.enterContext(tempfile.TemporaryDirectory())).resolve()
        self.input, self.tv, self.seal = (self.root / name for name in ("input", "tv", "sealed"))
        self.pin = source(self.input)
        self.refs = dict(paper2agent_sha256="a"*64, corpus=[
            dict(canonical_url="https://arxiv.org/abs/0000.0001", topic="momentum"),
            dict(canonical_url="https://arxiv.org/abs/0000.0002", topic="reversion")])

    def invoke(self, *argv, reject=False):
        out, err = StringIO(), StringIO()
        with redirect_stdout(out), redirect_stderr(err):
            if reject:
                with self.assertRaises(SystemExit) as caught:
                    custodian.main(list(map(str, argv)))
                self.assertEqual(caught.exception.code, 2)
                self.assertNotIn(str(self.root), err.getvalue())
                self.assertEqual(out.getvalue(), "")
                return
            self.assertEqual(custodian.main(list(map(str, argv))), 0)
        return decode(out.getvalue().encode())

    def partition(self, *extra, dest=None, root=None, pin=None, venue="coinbase",
                  frame="1d", reject=False):
        return self.invoke("partition", "--lake", root or self.input, "--source-sha256", pin or self.pin,
                           "--venue", venue, "--timeframe", frame, "--out-trainval", dest or self.tv,
                           *extra, reject=reject)

    def diagnostics(self, pin, name="diag", approved=None, reject=False):
        return self.invoke("diagnostics", "--lake", self.tv, "--manifest-sha256", pin,
                           "--references", encode(self.refs).decode(),
                           "--references-sha256", approved or identity(self.refs),
                           "--out-diagnostics", self.root / name, reject=reject)

    def test_physical_split_and_brief(self):
        result = self.partition("--out-holdout", self.seal)
        pin = result["manifest_sha256"]
        meta = projection.header(self.tv, pin, "coinbase")
        self.assertEqual([meta[k] for k in ("start", "validation", "end", "holdout_end")],
                         [START + d*DAY for d in (0, 31, 42, 53)])
        manifest = decode((self.tv / "manifest.json").read_bytes())
        self.assertEqual((self.tv / "manifest.json").read_bytes(), encode(manifest))
        self.assertEqual(pin, identity(manifest["manifest"]))
        parent = decode((self.input / "manifest.json").read_bytes())["manifest"]
        self.assertEqual((self.tv / "parent.json").read_bytes(), encode(parent))
        names = {p + ".json" for p in meta["trainval"].values()}
        self.assertEqual({p.name for p in self.tv.iterdir()}, names | {"parent.json", "manifest.json"})
        self.assertEqual({p.name for p in self.seal.iterdir()}, {"manifest.json", "tape.json"})
        sealed = decode((self.seal / "manifest.json").read_bytes())
        self.assertEqual(sealed["sha256"], result["holdout_manifest_sha256"])
        self.assertEqual(identity(sealed["manifest"]), sealed["sha256"])
        tape = (self.seal / "tape.json").read_bytes()
        self.assertEqual(digest(tape), sealed["manifest"]["tape_sha256"])
        suffixes = decode(tape)
        for s in UNIVERSE:
            key = meta["trainval"][s]
            raw = (self.tv / (key + ".json")).read_bytes()
            self.assertEqual(digest(raw), key)
            prefix = decode(raw)
            self.assertEqual(raw, encode(prefix))
            self.assertEqual([r["ts"] for r in prefix], list(range(START, meta["end"], DAY)))
            self.assertEqual([r["ts"] for r in suffixes[s]],
                             list(range(meta["end"], meta["holdout_end"], DAY)))
            original = lake.read(self.input, parent["series"][s + ":1Day"])
            self.assertEqual(prefix + suffixes[s],
                             [dict(ts=START + i*DAY, **{k: str(row[k]) for k in "ohlc"})
                              for i, row in enumerate(original)])
        # Neither the mixed source nor the sealed tape is available to diagnostics.
        self.input.rename(self.root / "hidden")
        self.seal.rename(self.root / "hidden-seal")
        allowed = {(self.tv / n).resolve() for n in names | {"manifest.json", "parent.json"}}
        real = projection.read

        def guarded(path, limit):
            self.assertIn(path.resolve(), allowed)
            return real(path, limit)

        with patch.object(projection, "read", guarded):
            evidence = self.diagnostics(pin)["evidence_sha256"]
            self.assertEqual(self.diagnostics(pin, "again")["evidence_sha256"], evidence)
        path = self.root / "diag" / "diagnostics.json"
        self.assertEqual(path.read_bytes(), (self.root / "again" / path.name).read_bytes())
        self.assertEqual(path.read_bytes(), encode(decode(path.read_bytes())))
        self.assertEqual(path.with_suffix(".sha256").read_text(), evidence + "\n")
        brief = researcher.brief(path, evidence, meta, pin)
        self.assertEqual((brief["regime"], brief["volatility"]), ("trend", "low"))
        self.assertNotIn("holdout", encode(brief).decode())
        researcher.validate(researcher.local(brief), brief)

    def test_aligned_secondary_factory_intake_without_scoring(self):
        primary = self.partition()["manifest_sha256"]
        other, dest = self.root / "secondary", self.root / "overlap"
        options = ("--primary", self.tv, "--primary-sha256", primary)
        pin = source(other, "alpaca", offset=4)
        overlap = self.partition(*options, venue="alpaca", root=other, dest=dest,
                                 pin=pin)["manifest_sha256"]
        meta = projection.header(dest, overlap, "alpaca")
        self.assertEqual(meta["start"], START + 4*DAY)
        argv = ["run", "--lake", self.tv, "--manifest-sha256", primary,
                "--alpaca-overlap-lake", dest, "--alpaca-manifest-sha256", overlap,
                "--ledger", self.root / "test.jsonl", "--out-manifests", self.root / "inactive"]
        with patch.object(factory, "screen", side_effect=ValueError("stop before scoring")) as gate:
            report = factory.run(factory.arguments(list(map(str, argv))))
        gate.assert_called_once()
        self.assertEqual(report["screening"], "NOT_SCORED")
        self.assertEqual(report["overlap_source_sha256"], pin)
        for panel in gate.call_args.args[2:4]:
            self.assertEqual(set(panel), set(UNIVERSE))
            self.assertEqual(panel["BTC/USD"][-1]["known"], meta["end"])
        for offset, change in ((12, None), (4, lambda rows: rows.pop(32))):
            pin = source(other, "alpaca", offset=offset, mutate=change)
            self.partition(*options, venue="alpaca", root=other, dest=self.seal, pin=pin, reject=True)
        self.partition(*options, venue="alpaca", root=other, dest=self.seal,
                       frame="1h", pin=pin, reject=True)
        self.assertFalse(self.seal.exists())

    def test_three_missing_hours_through_both_clis(self):
        # 680 Train+Val days, of which 517 have secondary coverage.
        # Use a repeatable channel breakout and reversal on the first asset.
        def cycle(i, day):
            phase = day % 20
            # The first series retreats before its reset. The second
            # loses the whole upswing at reset and must fail after costs.
            return 1000 + 10*(min(phase, 32-phase) if not i else phase) + i

        missing = [START + 180*DAY, START + 522*DAY + 12*3600, START + 680*DAY - 3600]

        def sparse(rows):
            rows[:] = [r for r in rows if custodian.utc(r["t"]) not in missing]

        other, dest = self.root / "secondary", self.root / "overlap"
        pin = source(self.input, frame="1h", days=850, price_at=cycle)
        primary = self.partition(frame="1h", pin=pin)["manifest_sha256"]
        pin = source(other, "alpaca", "1h", offset=163, days=850, mutate=sparse, price_at=cycle)
        secondary = self.partition("--primary", self.tv, "--primary-sha256", primary,
                                   venue="alpaca", frame="1h", root=other, dest=dest,
                                   pin=pin)["manifest_sha256"]
        meta = projection.header(dest, secondary, "alpaca")
        self.assertEqual((meta["end"]-meta["start"])//3600, 12408)
        self.assertEqual(meta["missing_buckets"], 3)
        self.assertEqual(meta["gap_timestamps"], {s: missing if not i else []
                                                 for i, s in enumerate(UNIVERSE)})
        observed = projection.load(dest, meta, UNIVERSE)
        self.assertEqual([len(observed[s]) for s in UNIVERSE], [12405]+[12408]*5)
        self.assertFalse(set(missing) & {r["ts"] for r in observed[UNIVERSE[0]]})

        packet = dict(schema="crypto-rules/v5", venue="alpaca", timeframe="1h",
                      symbol=UNIVERSE[0], position="LONG", cash="zero", min_hold_hours=0,
                      cooldown_hours=0, session_utc_start=0, session_utc_end=0,
                      atr_period=0, atr_trail_mult_bps=0)
        proposals = self.root / "batch.jsonl"
        proposals.write_bytes(b"".join(encode(dict(
            packet=dict(packet, symbol=UNIVERSE[int(n == 4)],
                        signals=[dict(kind="donchian_channel", n=n, m=1)]),
            rationale="Invented breakout", citations=["invented"])) for n in (2, 3, 4)))
        argv = ["run", "--lake", self.tv, "--manifest-sha256", primary,
                "--alpaca-overlap-lake", dest, "--alpaca-manifest-sha256", secondary,
                "--ledger", self.root / "ledger.jsonl", "--proposals", proposals,
                "--out-manifests", self.root / "inactive"]
        output = StringIO()
        with redirect_stdout(output):
            self.assertEqual(factory.main(list(map(str, argv))), 0, output.getvalue())
        report = json.loads(output.getvalue())
        self.assertEqual((report["holdout"], report["emitted"], report["source"]),
                         ("SEALED", 0, "SYNTHETIC"))
        self.assertEqual(len(report["candidates"]), 3)
        for i, row in enumerate(report["candidates"]):
            overlap = row["overlap"]
            self.assertEqual((row["days"], overlap["overlap_days"]), (170, 167 if i < 2 else 170))
            self.assertGreater(overlap["signal_agreement"], .9)
            self.assertGreater(overlap["net_correlation"], .8)
            self.assertEqual(overlap["concordant"], i < 2, overlap)
            self.assertGreater(overlap["overlap_expectancies"][0],
                               overlap["overlap_expectancies"][2])

    def test_gap_cap_and_primary_rejection(self):
        # Exactly one of 200 expected days, including a missing last bucket.
        pin = source(self.input, days=250)
        primary = self.partition(pin=pin)["manifest_sha256"]
        other = self.root / "secondary"
        options = ("--primary", self.tv, "--primary-sha256", primary)
        pin = source(other, "alpaca", mutate=lambda rows: rows.pop(199), days=250)
        dest = self.root / "allowed"
        result = self.partition(*options, venue="alpaca", root=other, dest=dest, pin=pin)
        meta = projection.header(dest, result["manifest_sha256"], "alpaca")
        self.assertEqual(meta["missing_buckets"], 1)
        self.assertEqual(meta["gap_timestamps"][UNIVERSE[0]], [START + 199*DAY])
        self.assertEqual(len(projection.load(dest, meta, UNIVERSE)[UNIVERSE[0]]), 199)
        pin = source(other, "alpaca", mutate=lambda rows: (rows.pop(199), rows.pop(198)), days=250)
        self.partition(*options, venue="alpaca", root=other, dest=self.seal, pin=pin, reject=True)
        pin = source(self.input, mutate=lambda rows: rows.pop(199), days=250)
        self.partition(dest=self.seal, pin=pin, reject=True)
        self.assertFalse(self.seal.exists())

    def test_hourly_and_exact_thresholds(self):
        pin = source(self.input, frame="1h")
        result = self.partition(pin=pin, frame="1h")
        meta = projection.header(self.tv, result["manifest_sha256"], "coinbase")
        rows = projection.load(self.tv, meta, UNIVERSE)
        self.assertEqual(len(rows["BTC/USD"]), 42*24)
        self.assertEqual(custodian.classify(rows, "1h"), ("trend", "low"))
        for prices, expected in [
                (["100", "100.999999999999999999"], ("trend", "low")),
                (["100", "101"], ("trend", "normal")),
                (["100", "103"], ("trend", "high")),
                (["100", "105", "100"], ("range", "high")),
                (["100", "103", "102"], ("mixed", "normal"))]:
            self.assertEqual(custodian.classify({"s": [{"c": c} for c in prices]}, "1d"), expected)

    def test_reject_locations(self):
        link = self.root / "alias"
        link.symlink_to(self.root)
        repo = self.root / "repo"
        repo.mkdir()
        with patch.object(custodian, "REPO", repo):
            self.partition(dest=repo / "forbidden", reject=True)
        for path in (self.input, self.input / "nested", self.root,
                     link / "escaped", self.root / "x" / ".." / "escaped", link):
            self.partition(dest=path, reject=True)
        for path in (self.tv, self.tv / "nested", self.input / "nested", link / "escaped"):
            self.partition("--out-holdout", path, reject=True)
        self.partition(root=link / "input", reject=True)
        self.assertFalse(self.tv.exists())
        self.assertFalse((self.root / "escaped").exists())
        self.tv.mkdir()
        self.partition(reject=True)
        self.assertFalse(list(self.tv.iterdir()))

    def test_reject_source(self):
        self.partition(pin="0"*64, reject=True)
        self.partition(root=self.root / "absent", reject=True)
        for change in (lambda r: r.pop(2), lambda r: r.pop(-2),
                       lambda r: r[1].update(t=r[0]["t"]), lambda r: r[1].update(l=500),
                       lambda r: r[0].update(c=True), lambda r: r[0].update(c="100"),
                       lambda r: r[0].update(v=-1), lambda r: r[0].update(extra=1)):
            pin = source(self.input, mutate=change)
            self.partition(pin=pin, reject=True)
            self.assertFalse(self.tv.exists())
        pin = source(self.input)
        obj = next(iter(lake.catalog(self.input).values()))["sha256"]
        path = self.input / "objects" / (obj + ".json")
        data = path.read_bytes()
        path.write_bytes(data + b" ")
        self.partition(pin=pin, reject=True)
        path.unlink()
        self.partition(pin=pin, reject=True)
        backup = self.root / "backup"
        backup.write_bytes(data)
        path.symlink_to(backup)
        self.partition(pin=pin, reject=True)
        self.assertFalse(self.tv.exists())

    def test_pinned_decimal_tokens_and_metadata(self):
        manifest = self.input / "manifest.json"
        parent = decode(manifest.read_bytes())["manifest"]
        entry = parent["series"][UNIVERSE[0] + ":1Day"]
        base = (self.input / "objects" / (entry["sha256"] + ".json")).read_bytes()

        def repin(raw):
            entry["sha256"] = digest(raw)
            (self.input / "objects" / (entry["sha256"] + ".json")).write_bytes(raw)
            pin = identity(parent)
            manifest.write_bytes(encode(dict(manifest=parent, sha256=pin)))
            return pin

        for bad in (b'1e999999', b'1e-19', b'NaN', b'100,"c":100'):
            self.partition(pin=repin(base.replace(b'"c":100,', b'"c":' + bad + b',', 1)),
                           reject=True)
        entry["extra"] = {"unapproved": "metadata"}
        self.partition(pin=repin(base), reject=True)
        del entry["extra"]
        self.assertFalse(self.tv.exists())
        raw = base.replace(b'"c":100,', b'"c":100.000000000000000001,', 1)
        raw = raw.replace(b'"v":0', b'"v":1e-8')
        pin = self.partition(pin=repin(raw))["manifest_sha256"]
        meta = projection.header(self.tv, pin, "coinbase")
        rows = projection.load(self.tv, meta, [UNIVERSE[0]])[UNIVERSE[0]]
        self.assertEqual(rows[0]["c"], "100.000000000000000001")

    def test_reject_evidence(self):
        pin = self.partition()["manifest_sha256"]
        self.diagnostics("0"*64, reject=True)
        self.diagnostics(pin, approved="0"*64, reject=True)
        self.diagnostics(pin, name="tv/subdir", reject=True)
        papers = self.refs["corpus"]
        for paper in papers:
            self.refs["corpus"] = [paper]
            self.diagnostics(pin, reject=True)
            self.assertFalse((self.root / "diag").exists())
        self.refs["corpus"] = papers
        original = self.refs["corpus"][0]["canonical_url"]
        self.refs["corpus"][0]["canonical_url"] = "https://example.invalid"
        self.diagnostics(pin, reject=True)
        self.refs["corpus"][0]["canonical_url"] = original
        obj = next(iter(projection.header(self.tv, pin, "coinbase")["trainval"].values()))
        path = self.tv / (obj + ".json")
        path.write_bytes(path.read_bytes() + b" ")
        self.diagnostics(pin, reject=True)
        self.assertFalse((self.root / "diag").exists())

    def test_etf_partition_and_small_cli(self):
        from research.datalake.test_alpaca_etf import fixture
        from research.factory import screener

        schedule, calendar_pin, response = fixture()
        root = self.root / "etf"
        pin = lake.store_etf(root, schedule, calendar_pin, response)
        opts = dict(venue="alpaca-etf", root=root, pin=pin)
        self.partition("--out-holdout", self.seal, reject=True, **opts)
        self.partition(frame="1h", reject=True, **opts)
        self.partition("--primary", self.input, reject=True, **opts)
        self.assertFalse(self.seal.exists())
        projection_pin = self.partition(**opts)["manifest_sha256"]
        meta = projection.header(self.tv, projection_pin, "alpaca-etf")
        sessions = schedule["sessions"]
        self.assertEqual((meta["validation"], meta["end"]), (sessions[59], sessions[79]))
        self.assertEqual(meta["sessions"], sessions[:79])
        self.assertEqual(meta["provenance"]["adjustment"], "all")
        with self.assertRaises(ValueError):
            projection.header(self.tv, projection_pin, "alpaca")
        (root / "objects").rename(root / "unavailable")
        panel = projection.load(self.tv, meta, ["SPY"])
        self.assertEqual([r["ts"] for r in panel["SPY"]], sessions[:79])
        self.assertEqual(panel["SPY"][0]["o"], "102.000000000000000001")
        out = StringIO()
        with redirect_stdout(out):
            self.assertEqual(screener.main(["--lake", str(self.tv), "--manifest-sha256", projection_pin,
                                            "--venue", "alpaca-etf", "--top-k", "2"]), 0)
        report = decode(out.getvalue().encode())
        self.assertEqual((report["status"], report["emitted"]), ("NOT_QUALIFIED", 0))
        self.assertEqual(report["round_trips"], 2)
        self.assertEqual(len(report["last_pre_liquidation"]["sleeves"]), 2)
        self.assertTrue(report["synthetic"])

    def test_etf_repin_does_not_bypass_adjustment(self):
        from research.datalake.test_alpaca_etf import fixture

        root = self.root / "etf"
        source_pin = lake.store_etf(root, *fixture())
        self.partition(venue="alpaca-etf", root=root, pin=source_pin)
        parent = decode((self.tv / "parent.json").read_bytes())
        meta = decode((self.tv / "manifest.json").read_bytes())["manifest"]

        def write_manifest(path, payload):
            new = identity(payload)
            (path / "manifest.json").write_bytes(encode(dict(manifest=payload, sha256=new)))
            return new

        for mutate in (lambda m: m["provenance"].update(adjustment="raw"),
                       lambda m: m.pop("provenance"), lambda m: m["sessions"].pop(),
                       lambda m: m.update(missing_buckets=0), lambda m: m.update(validation=m["start"])):
            changed = decode(encode(meta))
            mutate(changed)
            with self.assertRaises(ValueError):
                projection.header(self.tv, write_manifest(self.tv, changed), "alpaca-etf")

        # Validate even the objects outside a single-symbol proposal.
        obj = decode((self.tv / (meta["trainval"]["ETHA"]+".json")).read_bytes())
        for mutate in (lambda x: x["provenance"].pop("dividends"),
                       lambda x: x["bars"].pop(5), lambda x: x.update(symbol="SPY")):
            changed = decode(encode(obj))
            mutate(changed)
            key = identity(changed)
            (self.tv / (key+".json")).write_bytes(encode(changed))
            altered = dict(meta, trainval=dict(meta["trainval"], ETHA=key))
            header = projection.header(self.tv, write_manifest(self.tv, altered), "alpaca-etf")
            with self.assertRaises(ValueError):
                projection.load(self.tv, header, ["SPY"])

        # Rehash the source bytes and catalog after an object-only downgrade.
        entry = parent["series"]["GLD"]
        source = decode((root / "objects" / (entry["sha256"]+".json")).read_bytes())
        source["provenance"]["adjustment"] = "split"
        key = identity(source)
        (root / "objects" / (key+".json")).write_bytes(encode(source))
        altered = decode(encode(parent))
        altered["series"]["GLD"]["sha256"] = key
        self.partition(venue="alpaca-etf", root=root, dest=self.root / "bad",
                       pin=write_manifest(root, altered), reject=True)
        self.assertFalse((self.root / "bad").exists())

        for mutate in (lambda p: p["series"]["SPY"]["provenance"].update(adjustment="raw"),
                       lambda p: p["provenance"].pop("splits"), lambda p: p.update(synthetic=False)):
            changed = decode(encode(parent))
            mutate(changed)
            new = write_manifest(root, changed)
            self.partition(venue="alpaca-etf", root=root, dest=self.root / "bad", pin=new, reject=True)
            (self.tv / "parent.json").write_bytes(encode(changed))
            with self.assertRaises(ValueError):
                projection.header(self.tv, write_manifest(self.tv, dict(meta, source_sha256=new)), "alpaca-etf")

    def test_provider_contract_requires_independent_pins(self):
        from research.datalake.test_alpaca_etf import provider_contract_fixture
        from research.factory import screener

        schedule, cal, response, source_pin = provider_contract_fixture()
        root = self.root / "invented-provider-contract"
        lake.store_etf(root, schedule, cal, response, source_pin=source_pin)
        venue = "alpaca-etf"
        pin = self.partition("--calendar-sha256", cal, root=root, venue=venue,
                             pin=source_pin)["manifest_sha256"]
        keys = dict(source_pin=source_pin, calendar_pin=cal)
        meta = projection.header(self.tv, pin, venue, **keys)
        self.assertIs(meta["synthetic"], False)
        self.assertEqual(meta["provenance"], response["provenance"])
        self.assertEqual(set(projection.load(self.tv, meta, meta["trainval"])), set(response["bars"]))
        with patch.object(projection, "read", side_effect=AssertionError("unverified object read")):
            with self.assertRaises(ValueError):
                projection.load(self.tv, dict(meta), ["SPY"])
            meta["sessions"].pop()
            with self.assertRaises(ValueError):
                projection.load(self.tv, meta, ["SPY"])
        for bad in (None, "b"*64):
            for field in keys:
                with self.subTest(field=field), self.assertRaises(ValueError):
                    projection.header(self.tv, pin, venue, **dict(keys, **{field: bad}))
        with self.assertRaises(ValueError):
            screener.screen_small(self.tv, pin, venue)
        # Capture only in memory. No invented result is provider evidence.
        out = StringIO()
        with redirect_stdout(out):
            self.assertEqual(screener.main(["--lake", str(self.tv), "--manifest-sha256", pin,
                                            "--venue", venue, "--calendar-sha256", cal,
                                            "--source-sha256", source_pin]), 0)
        report = decode(out.getvalue().encode())
        self.assertIs(report["synthetic"], False)
        self.assertEqual((report["status"], report["emitted"]), ("NOT_QUALIFIED", 0))
        self.assertEqual(report["last_pre_liquidation"]["cash_usd"], "50")

        parent = decode((self.tv / "parent.json").read_bytes())
        doc = decode((self.tv / "manifest.json").read_bytes())["manifest"]
        altered = dict(doc, trainval=dict(doc["trainval"], GLD="c"*64))
        (self.tv / "manifest.json").write_bytes(encode(dict(manifest=altered, sha256=identity(altered))))
        with self.assertRaises(ValueError):
            projection.header(self.tv, identity(altered), venue, **keys)
        self.assertEqual(identity(parent), source_pin)

    def test_provider_refusals_precede_object_access(self):
        from research.datalake.test_alpaca_etf import provider_contract_fixture

        schedule, cal, response, pin = provider_contract_fixture()
        root = self.root / "invented-provider-contract"
        lake.store_etf(root, schedule, cal, response, source_pin=pin)
        parent = decode((root / "manifest.json").read_bytes())["manifest"]
        original = projection.read

        def metadata_only(path, limit):
            self.assertEqual(path.name, "manifest.json")
            return original(path, limit)

        def refuse(*extra, source=pin):
            self.partition(*extra, root=root, venue="alpaca-etf", pin=source, reject=True)
            self.assertFalse(self.tv.exists())

        with patch.object(projection, "read", side_effect=metadata_only):
            refuse()
            refuse("--calendar-sha256", "a"*64)
            refuse("--calendar-sha256", cal, source="b"*64)
            extra = root / "objects" / "unlisted.json"
            extra.write_bytes(b"unexpected")
            refuse("--calendar-sha256", cal)
            extra.unlink()
            for mutate in (lambda p: p["series"].pop("SPY"),
                           lambda p: p.update(holdout_sha256="a"*64),
                           lambda p: p["provenance"].update(adjustment="split"),
                           lambda p: p["series"]["XLE"]["provenance"].update(feed="synthetic"),
                           lambda p: p["series"]["XLE"]["provenance"].pop("dividends"),
                           lambda p: p["series"]["XLE"].update(count=80),
                           lambda p: p["series"]["XLE"].update(start=schedule["sessions"][1]),
                           lambda p: p["series"]["XLE"].update(end_exclusive=schedule["sessions"][80]),
                           lambda p: p["series"]["XLE"].update(sessions_sha256="0"*64),
                           lambda p: p["series"]["XLE"].update(trainval_sha256=""),
                           lambda p: p["series"]["XLE"].update(sha256="../invalid")):
                changed = decode(encode(parent))
                mutate(changed)
                new = identity(changed)
                (root / "manifest.json").write_bytes(encode(dict(manifest=changed, sha256=new)))
                refuse("--calendar-sha256", cal, source=new)

    def test_provider_object_must_match_prefix_and_feed(self):
        from research.datalake.test_alpaca_etf import provider_contract_fixture

        schedule, cal, response, pin = provider_contract_fixture()
        for i, mutate in enumerate((
                lambda obj: obj["bars"].append(dict(obj["bars"][-1], session=schedule["sessions"][79])),
                lambda obj: obj["bars"][-1].update(session=schedule["sessions"][79]),
                lambda obj: obj["provenance"].update(feed="synthetic"),
                lambda obj: obj["provenance"].update(adjustment="raw"),
                lambda obj: obj["bars"][0].update(h="999"))):
            root = self.root / f"invented-contract-{i}"
            lake.store_etf(root, schedule, cal, response, source_pin=pin)
            parent = decode((root / "manifest.json").read_bytes())["manifest"]
            entry = parent["series"]["SPY"]
            path = root / "objects" / (entry["sha256"]+".json")
            obj = decode(path.read_bytes())
            mutate(obj)
            path.unlink()
            entry["sha256"] = identity(obj)
            (root / "objects" / (entry["sha256"]+".json")).write_bytes(encode(obj))
            new = identity(parent)
            (root / "manifest.json").write_bytes(encode(dict(manifest=parent, sha256=new)))
            self.partition("--calendar-sha256", cal, root=root, venue="alpaca-etf", pin=new, reject=True)
            self.assertFalse(self.tv.exists())
