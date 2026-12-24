"""Invented inputs only. Even the CLI runs in-process with sockets disabled."""
from contextlib import redirect_stdout
from datetime import datetime, timezone
from io import StringIO
import json
from pathlib import Path
import socket
import sqlite3
import tempfile
import unittest
from unittest.mock import patch

from research.factory import __main__ as cli, generator as gen, projection as proj, screener as sc
from research.factory.ledger import decode, digest, encode, experiment, identity
from research.intake.v5_1 import UNIVERSE
from research.factory.projection import DAY


def stamp(ts):
    return datetime.fromtimestamp(ts, timezone.utc).isoformat().replace("+00:00", "Z")


def prices(n, step=DAY, shift=0):
    for i in range(n):
        phase = (i+shift) % 32
        c = 1000 + 10*min(phase, 32-phase) - 50*(phase == 17)
        yield dict(ts=1577836800+i*step, o=str(c-3+i % 7), h=str(c+4), l=str(c-4), c=str(c))


def v5():
    signals = [dict(kind=k, n=n, m=m) for k, n, m in
               (("sma_cross", 3, 8), ("ema_cross", 4, 10), ("donchian_channel", 5, 3),
                ("atr_breakout", 5, 2500), ("rsi14", 30, 70))]
    return dict(schema=gen.V5, venue="alpaca", symbol="BTC/USD", timeframe="1h",
                position="LONG", cash="zero", min_hold_hours=3, cooldown_hours=6,
                session_utc_start=0, session_utc_end=0, atr_period=14, atr_trail_mult_bps=25000,
                signals=signals)


def publish(root, meta):
    pin = identity(meta)
    (root / "manifest.json").write_bytes(encode(dict(manifest=meta, sha256=pin)))
    return pin


def fixture(root, venue="coinbase", shift=0, days=200):
    root.mkdir()
    start = 1577836800
    meta = dict(schema="gelt.train-val.v1", venue=venue, timeframe="1d", start=start,
                validation=start+days*3//5*DAY, end=start+days*4//5*DAY,
                holdout_end=start+days*DAY, source_objects={}, trainval={})
    parent = dict(schema_version=1, series={}, synthetic=True)
    for j, symbol in enumerate(UNIVERSE):
        raw = encode(list(prices(days*4//5, shift=j+shift)))
        pin = digest(raw)
        (root / (pin + ".json")).write_bytes(raw)
        meta["trainval"][symbol] = pin
        key = identity([venue, symbol, "invented parent", days])
        meta["source_objects"][symbol] = key
        parent["series"][symbol+":1Day"] = dict(
            symbol=symbol, timeframe="1Day", sha256=key, start=stamp(start), end=stamp(start+days*DAY),
            feed="synthetic", source="fixture:" + venue)
    (root / "parent.json").write_bytes(encode(parent))
    meta["source_sha256"] = identity(parent)
    return meta


class Factory(unittest.TestCase):
    def setUp(self):
        for name in ("socket", "create_connection", "getaddrinfo"):
            self.enterContext(patch.object(socket, name, side_effect=AssertionError("network forbidden")))
        self.root = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.lake = self.root / "input"
        self.ledger = self.root / "ledger.jsonl"
        self.inbox = self.root / "never-created"
        self.proposals = self.root / "hypotheses.jsonl"
        self.batch = list(gen.grammar())

    def invoke(self, pin, *extra, code=0):
        self.proposals.write_bytes(b"".join(map(encode, self.batch)))
        argv = ["run", "--lake", self.lake, "--ledger", self.ledger, "--proposals", self.proposals,
                "--manifest-sha256", pin, "--out-manifests", self.inbox, *extra]
        buf = StringIO()
        with redirect_stdout(buf):
            got = cli.main(list(map(str, argv)))
        self.assertEqual(got, code, buf.getvalue())
        result = json.loads(buf.getvalue())
        self.assertEqual(result["status"], "NOT_QUALIFIED")
        self.assertEqual(result["emitted"], 0)
        self.assertFalse(self.inbox.exists())
        return result

    def test_preregistration_and_airlock(self):
        meta = fixture(self.lake)
        pin = publish(self.lake, meta)
        allowed = {p.name for p in self.lake.iterdir()}
        sealed = self.lake / "holdout.json"
        sealed.write_text("unreadable to the screen")
        real = proj.read

        def guarded(path, limit):
            self.assertIn(path.name, allowed)
            if path.stem in meta["trainval"].values():
                rows = self.ledger.read_bytes().splitlines()
                self.assertEqual(len(rows), 1)
                reg = decode(rows[0])["data"]
                self.assertEqual(len(reg["candidates"]), 3)
                self.assertEqual(reg["holdout"], identity(reg["sealed"]))
            return real(path, limit)

        with patch.object(proj, "read", guarded):
            result = self.invoke(pin)
        self.assertEqual(result["source"], "SYNTHETIC")
        self.assertEqual(result["roster"], "ACTIVE_ROSTER_UNPROVED")
        for row in result["candidates"]:
            self.assertEqual(row["days"], 40)
            self.assertIn("roster", row["failed_or_unproved"])
            self.assertIn("venue_concordance", row["failed_or_unproved"])
            self.assertIsNone(row["dsr"])
        before = self.ledger.read_bytes()
        first, last = map(json.loads, before.splitlines())
        self.assertEqual(last["registration"], first["sha256"])
        self.assertEqual(last["previous"], first["sha256"])
        self.assertEqual(last["data"], result)
        self.inbox = self.root / "different"
        self.batch[0]["packet"]["window"] += 1
        self.assertIn("reserved", self.invoke(pin, code=2)["reason"])
        self.assertEqual(self.ledger.read_bytes(), before)
        self.ledger.write_bytes(before.replace(b"REGISTER", b"REGISTEr"))
        self.assertIn("chain", self.invoke(pin, code=2)["reason"])

    def test_mixed_catalog_refused_before_object_access(self):
        self.lake.mkdir()
        pin = publish(self.lake, dict(schema_version=1, series={"BTC/USD:1Day": {}}))
        with patch.object(cli, "load", side_effect=AssertionError("read mixed bars")):
            self.assertEqual(self.invoke(pin, code=2)["reason"], "PREPARTITIONED_TRAIN_VAL_REQUIRED")
            self.assertIn("pin", self.invoke("0"*64, code=2)["reason"])
        self.assertFalse(self.ledger.exists())

    def test_projection_integrity_and_cutoff(self):
        meta = fixture(self.lake)
        wrong = dict(meta, end=meta["end"]+DAY)
        self.assertIn("split", self.invoke(publish(self.lake, wrong), code=2)["reason"])
        pin = publish(self.lake, meta)
        path = self.lake / (meta["trainval"]["BTC/USD"]+".json")
        path.write_bytes(path.read_bytes()+b" ")
        result = self.invoke(pin, code=2)
        self.assertEqual(result["screening"], "NOT_SCORED")
        self.assertIn("object pin", result["reason"])
        self.assertEqual(len(self.ledger.read_bytes().splitlines()), 2)

    def test_missing_and_corpus(self):
        db = self.root / "corpus.db"
        conn = sqlite3.connect(db)
        conn.executescript("""PRAGMA user_version=1;
            CREATE TABLE papers(paper_id,canonical_url,blocker_tags_json,duplicate_of,stage);
            INSERT INTO papers VALUES('paper','https://example.invalid/p','["intrabar_stop"]',NULL,'not_representable');""")
        conn.close()
        before = db.read_bytes()
        self.batch[0]["packet"]["feature"] = "order_imbalance"
        self.batch[1]["requires"] = ["intrabar_fills"]
        result = self.invoke(publish(self.lake, fixture(self.lake)), "--corpus", db)
        self.assertEqual(db.read_bytes(), before)
        self.assertEqual(result["missing_count"], 3)
        receipts = (self.root / "missing_primitives.jsonl").read_bytes().splitlines()
        self.assertEqual([decode(x)["missing"] for x in receipts],
                         [["order_imbalance"], ["intrabar_fills"], ["intrabar_stop"]])
        self.assertIn("limitation", result["family"])
        self.batch[2]["corpus_id"] = "paper"
        self.proposals.write_bytes(b"".join(map(encode, self.batch)))
        with self.assertRaisesRegex(ValueError, "unmatched"):
            gen.intake(self.proposals, db, 8)
        self.batch[2]["citations"] = ["https://example.invalid/p"]
        self.proposals.write_bytes(b"".join(map(encode, self.batch)))
        candidates, gaps, _ = gen.intake(self.proposals, db, 8)
        self.assertEqual(candidates, [])
        self.assertEqual(gaps[-1]["missing"], ["intrabar_stop"])

    def test_strict_packets_and_limits(self):
        for bad in (b'{"k":1,"k":2}', b'{"k":-0}', b'{"k":2.0}', b'{"k":NaN}'):
            with self.assertRaises(ValueError):
                decode(bad)
        for p in (dict(v5(), session_utc_end=24), dict(v5(), atr_period=0),
                  dict(v5(), cooldown_hours=True), dict(v5(), signals=v5()["signals"]*2),
                  dict(self.batch[0]["packet"], window=False), dict(self.batch[1]["packet"], extra=True)):
            with self.assertRaises(ValueError):
                gen.compile_rule(p)
        for batch in (self.batch[:2], self.batch*3, self.batch[:1]*3,
                      [dict(self.batch[0], citations=[])]+self.batch[1:]):
            self.proposals.write_bytes(b"".join(map(encode, batch)))
            with self.assertRaises(ValueError):
                gen.intake(self.proposals, None, 8)
        with self.assertRaises(ValueError):
            gen.intake(None, None, 9)

    def test_manifest_fixture_only(self):
        for i, p in enumerate([v5()]+[r["packet"] for r in self.batch]):
            raw, pin = gen.candidate_manifest(p)
            path = self.root / (str(i)+".json")
            path.write_bytes(raw)
            self.assertEqual(digest(path.read_bytes()), pin)
            m = decode(raw)
            self.assertEqual(set(m), {"version","strategy_id","fee_bps","slippage_bps","starting_cash","rules"})
            self.assertEqual(m["version"], 1)
            self.assertRegex(m["strategy_id"], r"^[a-z][a-z0-9_-]{0,63}$")
            self.assertEqual(m["rules"], [gen.compile_rule(p)])
            self.assertEqual(m["fee_bps"], 50 if i == 3 else 25)
        self.assertEqual([gen.cost(s) for s in UNIVERSE], [50, 25, 25, 50, 50, 50])

    def test_hourly_latches(self):
        # Compare the FLEET-553 frozen vote/stop trace, including next-open timing.
        from research.intake import v5_hourly
        bars = list(prices(200, 3600))
        got = list(sc.hourly(gen.compile_rule(v5()), bars))
        self.assertEqual(got[16:], [[10000 if s["Long"] else 0] for s in v5_hourly.oracle(5)])

    def test_v52_wire_and_symbol_alignment(self):
        for tf, step in proj.STEP.items():
            for item in gen.grammar_v52(tf):
                p = item["packet"]
                if p["feature"] == sc.v5_2.PAIRS:
                    p["symbols"] = ["SOL/USD", "BTC/USD"]
                wire = sc.v5_2.emit(p)
                self.assertEqual(encode(p), wire + b"\n")
                self.assertNotEqual(digest(wire), identity(p))
                self.assertEqual(gen.compile_rule(p), p)
                if p["feature"] != sc.v5_2.PAIRS:
                    p["symbols"].reverse()
                keys = gen.symbols(p)
                panel = {s: [dict(b, symbol=s, known=b["ts"]+step)
                             for b in prices(96, step, j*7)] for j, s in enumerate(keys)}
                frames = ((rows[0]["known"], list(rows))
                          for rows in zip(*(panel[s][:-1] for s in keys), strict=True))
                expected = []
                for row in sc.v5_2.evaluate(wire, frames):
                    weights = {a["symbol"]: a["weight_bps"] for a in row}
                    expected.append([weights[s] for s in keys])
                self.assertTrue(any(map(any, expected)), p)
                self.assertEqual(list(sc.targets(p, panel))[1:], expected)
                path = sc.replay(p, panel, panel[keys[0]][48]["ts"])
                self.assertEqual(len(path["signals"]), 48)
                self.assertEqual(len(path["days"]), 48*step//DAY)

    def test_v52_donchian_cut(self):
        p = dict(list(gen.grammar_v52("1d"))[1]["packet"], symbols=["SOL/USD"],
                 window=5, target_vol_bps=10000)
        symbol = p["symbols"][0]
        bars = [dict(b, symbol=symbol, known=b["ts"]+DAY, o="100", h="101", l="99", c="100")
                for b in prices(23)]
        bars[20].update(c="110", h="111")
        bars[21].update(c="109", h="110")
        panel = {symbol: bars}
        self.assertTrue(list(sc.targets(p, panel))[22][0])
        flat = sc.replay(p, panel, bars[22]["ts"])
        self.assertEqual((flat["signals"], flat["sides"]), ([(False,)], 0))
        bars[21].update(c="112", h="113")
        entry = sc.replay(p, panel, bars[22]["ts"])
        self.assertEqual((entry["signals"], entry["sides"]), ([(True,)], 2))
        self.assertEqual(entry["days"], [tuple(float((1-sc.F(50*k, 10000))**2-1)
                                                for k in (1, 2, 3))])
        with self.assertRaises(ValueError):
            sc.replay(dict(p, window=22), panel, bars[22]["ts"])
        bars[21]["known"] += 1
        with self.assertRaises(ValueError):
            sc.replay(p, panel, bars[22]["ts"])

    def test_v52_hourly_three_schemas(self):
        meta = fixture(self.lake, days=20)
        meta["timeframe"] = "1h"
        parent = decode((self.lake / "parent.json").read_bytes())
        for j, symbol in enumerate(UNIVERSE):
            entry = parent["series"].pop(symbol+":1Day")
            parent["series"][symbol+":1Hour"] = dict(entry, timeframe="1Hour")
            raw = encode(list(prices(16*24, 3600, j)))
            meta["trainval"][symbol] = digest(raw)
            (self.lake / (digest(raw)+".json")).write_bytes(raw)
        (self.lake / "parent.json").write_bytes(encode(parent))
        meta["source_sha256"] = identity(parent)
        self.batch = [dict(self.batch[0], packet=v5()), self.batch[1], *gen.grammar_v52("1h")]
        self.batch[1]["packet"]["timeframe"] = "1h"
        result = self.invoke(publish(self.lake, meta))
        self.assertEqual(len(result["candidates"]), 5)
        self.assertEqual(result["holdout"], "SEALED")

    def test_v52_mixed_overlap(self):
        self.batch.extend(gen.grammar_v52("1d"))
        other = self.root / "other"
        meta = fixture(self.lake)
        secondary = fixture(other, "alpaca", 13)
        result = self.invoke(publish(self.lake, meta), "--alpaca-overlap-lake", other,
                             "--alpaca-manifest-sha256", publish(other, secondary))
        self.assertEqual(result["holdout"], "SEALED")
        self.assertEqual([c["sha256"] for c in result["candidates"]],
                         [identity(row["packet"]) for row in self.batch])
        for row in result["candidates"][3:]:
            self.assertEqual(row["overlap"]["overlap_days"], 40)
            self.assertIn("venue_concordance", row["failed_or_unproved"])

    def test_v51_unrestricted_targets_match_intake_oracle(self):
        for item in self.batch:
            p = gen.compile_rule(item["packet"])
            keys = p["symbols"]
            panel = {s: [dict(r, symbol=s, known=r["ts"]+DAY) for r in prices(96, shift=j)]
                     for j, s in enumerate(keys)}
            frames = ((rows[0]["known"], list(rows))
                      for rows in zip(*(panel[s][:-1] for s in keys), strict=True))
            expected = [[a["weight_bps"] for a in alloc]
                        for alloc in sc.v5_1.evaluate(encode(p), frames)]
            self.assertEqual(list(sc.targets(p, panel))[1:], expected)

    def test_v51_validation_starts_flat_with_warm_indicators(self):
        p = gen.compile_rule(self.batch[0]["packet"])
        symbol = p["symbols"][0]
        bars = [dict(b, symbol=symbol, known=b["ts"]+DAY, o="100", h="101", l="99", c="100")
                for b in prices(23)]
        # The first drop would open a training position at open 21.
        bars[20].update(c="90", l="90")
        for close, expected in (("98", False), ("80", True)):
            with self.subTest(close=close):
                # 98 is below the mean but inside the entry band. 80 is a
                # fresh entry, even though a carried trailing stop would fire.
                bars[21].update(o="90", h="98", l=str(min(90, int(close))), c=close)
                path = sc.replay(p, {symbol: bars}, bars[22]["ts"])
                self.assertEqual(path["signals"], [(expected,)])
                self.assertEqual(path["sides"], 2 if expected else 0)

    def test_hourly_validation_starts_flat(self):
        p = gen.compile_rule(dict(v5(), signals=[dict(kind="donchian_channel", n=5, m=3)],
                                  min_hold_hours=4, atr_trail_mult_bps=0))
        bars = [dict(b, known=b["ts"]+3600, o="100", h="101", l="99", c="100")
                for b in prices(48, 3600)]
        # A breakout at close 22 would enter at open 23, before validation.
        bars[22].update(h="110", c="110")
        bars[23].update(l="90", c="90")
        path = sc.replay(p, {"BTC/USD": bars}, bars[24]["ts"])
        self.assertEqual(path["sides"], 0)
        self.assertEqual(path["days"], [(0, 0, 0)])
        # A still-active training vote should enter at the first validation open.
        bars[23].update(l="99", c="100")
        path = sc.replay(p, {"BTC/USD": bars}, bars[24]["ts"])
        self.assertTrue(path["signals"][0][0])
        self.assertEqual(path["sides"], 2)

    def test_costs_and_real_overlap_logic(self):
        meta = fixture(self.lake)
        other = self.root / "other"
        secondary = fixture(other, "alpaca", 13)
        result = self.invoke(publish(self.lake, meta), "--alpaca-overlap-lake", other,
                             "--alpaca-manifest-sha256", publish(other, secondary))
        row = result["candidates"][-1]
        self.assertGreater(row["sides"], 0)
        a, b, c = row["expectancies"]
        self.assertGreater(a, b)
        self.assertGreater(b, c)
        self.assertLess(row["overlap"]["signal_agreement"], .8)
        self.assertIn("venue_concordance", row["failed_or_unproved"])
        path = dict(signals=[(True,)]*160, days=[(.03,.02,.01),(.04,.03,.02)]*80, sides=20)
        self.assertTrue(sc.concordance(path, path)["concordant"])
        reversed_path = dict(path, days=path["days"][::-1])
        self.assertFalse(sc.concordance(path, reversed_path)["concordant"])

    def test_overlap_must_cover_registered_primary_universe(self):
        # All proposals require only BTC. Two valid pins with the same
        # dates must still agree on the complete projected symbol set.
        primary = fixture(self.lake)
        other = self.root / "secondary"
        secondary = fixture(other, "alpaca")
        for key in ("trainval", "source_objects"):
            secondary[key] = {"BTC/USD": secondary[key]["BTC/USD"]}
        parent = decode((other / "parent.json").read_bytes())
        parent["series"] = {"BTC/USD:1Day": parent["series"]["BTC/USD:1Day"]}
        (other / "parent.json").write_bytes(encode(parent))
        secondary["source_sha256"] = identity(parent)
        secondary.update(missing_buckets=0, gap_timestamps={"BTC/USD": []})
        self.batch = [dict(self.batch[0], packet=dict(self.batch[0]["packet"], window=n))
                      for n in (5, 10, 20)]
        result = self.invoke(publish(self.lake, primary), "--alpaca-overlap-lake", other,
                             "--alpaca-manifest-sha256", publish(other, secondary), code=2)
        self.assertEqual(result["screening"], "NOT_SCORED")
        self.assertEqual(result["reason"], "overlap symbol set mismatch")

    def test_gap_metadata_and_pinned_rows_must_agree(self):
        meta = fixture(self.lake, "alpaca", days=250)
        symbol = UNIVERSE[0]
        gaps = {s: [] for s in UNIVERSE}
        ts = meta["validation"] + DAY
        gaps[symbol] = [ts]
        sparse = dict(meta, gap_timestamps=gaps, missing_buckets=1)
        for bad in (dict(meta, missing_buckets=0), dict(meta, gap_timestamps=gaps),
                    dict(sparse, missing_buckets=True), dict(sparse, missing_buckets=0),
                    dict(sparse, gap_timestamps={symbol: [ts]}),
                    dict(sparse, missing_buckets=2, gap_timestamps={**gaps, UNIVERSE[1]: [ts+DAY]}),
                    *(dict(sparse, gap_timestamps={**gaps, symbol: times}) for times in
                      ([ts, ts], [ts+DAY, ts], [True], [ts+1], [meta["end"]], None))):
            with self.assertRaises(ValueError):
                proj.header(self.lake, publish(self.lake, bad), "alpaca")
        # Even a correctly signed metadata claim must match each object.
        pin = publish(self.lake, sparse)
        with self.assertRaises(ValueError):
            proj.load(self.lake, proj.header(self.lake, pin, "alpaca"), [UNIVERSE[1]])
        rows = decode((self.lake / (meta["trainval"][symbol]+".json")).read_bytes())
        rows.pop(152)  # Same count, wrong timestamp.
        raw = encode(rows)
        meta["trainval"][symbol] = digest(raw)
        (self.lake / (digest(raw)+".json")).write_bytes(raw)
        for claimed in (meta, sparse):
            with self.assertRaises(ValueError):
                proj.load(self.lake, proj.header(self.lake, publish(self.lake, claimed),
                                                 "alpaca"), [symbol])
        primary = fixture(self.root / "primary", days=250)
        primary.update(missing_buckets=1, gap_timestamps=gaps)
        with self.assertRaises(ValueError):
            proj.header(self.root / "primary", publish(self.root / "primary", primary), "coinbase")

    def test_gap_edge_resets_all_legs_and_counts_only_adjacent_marks(self):
        # A missing BTC day breaks the entire ordered SOL/BTC book. A
        # thousandfold change across the break must have no return effect.
        keys = ["SOL/USD", "BTC/USD"]
        packet = dict(list(gen.grammar_v52("1d"))[2]["packet"], symbols=keys)
        meta = fixture(self.lake, "alpaca", days=250)
        gap = meta["start"] + 160*DAY
        meta.update(missing_buckets=1, gap_timestamps={k: [gap] if k == keys[1] else []
                                                      for k in UNIVERSE})
        for key in keys:
            rows = []
            for ts in range(meta["start"], meta["end"], DAY):
                if key == keys[1] and ts == gap:
                    continue
                price = "100" if ts < gap else "100000"
                rows.append(dict(ts=ts, o=price, h=price, l=price, c=price))
            raw = encode(rows)
            meta["trainval"][key] = digest(raw)
            (self.lake / (digest(raw)+".json")).write_bytes(raw)
        header = proj.header(self.lake, publish(self.lake, meta), "alpaca")
        panel = proj.load(self.lake, header, keys)

        def invested(p, run, first):
            self.assertEqual(list(run), keys)
            self.assertGreaterEqual(first, 21)
            self.assertEqual([r["ts"] for r in run[keys[0]]], [r["ts"] for r in run[keys[1]]])
            return [[10000, 0]] * len(run[keys[0]])

        with patch.object(sc, "targets", side_effect=invested) as decisions:
            path = sc.replay(packet, panel, meta["validation"])
        self.assertEqual(decisions.call_count, 2)
        self.assertEqual(path["dates"], [meta["start"]+i*DAY for i in
                                         [*range(150, 159), *range(182, 200)]])
        self.assertEqual(path["sides"], 4)
        for i, daily in enumerate(path["days"]):
            for stress, net in enumerate(daily, 1):
                self.assertEqual(net, -stress*50/10000 if i in (0, 8, 9, 26) else 0)
        with self.assertRaises(ValueError):
            sc.replay(packet, dict(panel), meta["validation"])

    def test_concordance_matches_calendar_and_requires_160_clean_days(self):
        dates = [1577836800+i*DAY for i in range(161)]
        days = [(.03,.02,.01), (.04,.03,.02)]*80
        active = [(True, False)]*24
        # The outlier and conflicting signals occur only on the omitted day.
        primary = dict(dates=dates, days=days[:80]+[(-.99,)*3]+days[80:],
                       signals=active*80+[(False,True)]*24+active*80, sides=30)
        for n in (159, 160):
            overlap = dict(dates=(dates[:80]+dates[81:])[:n], days=days[:n],
                           signals=active*n, sides=20)
            got = sc.concordance(primary, overlap)
            self.assertEqual(got["overlap_days"], n)
            self.assertEqual(got["signal_agreement"], 1)
            self.assertAlmostEqual(got["net_correlation"], 1)
            self.assertEqual(got["concordant"], n == 160)
        for invalid in (dates[:159]+[dates[158]], dates[:159]+[dates[-1]+DAY]):
            with self.assertRaises(ValueError):
                sc.concordance(primary, dict(overlap, dates=invalid))
        none = sc.concordance(primary, dict(dates=[], days=[], signals=[], sides=0))
        self.assertFalse(none["concordant"])
        self.assertIsNone(none["net_correlation"])

    def test_family_statistics_and_strict_cutoffs(self):
        paths = [dict(days=[((i%j-2)*.001,) for i in range(160)], sides=18) for j in (5,6,7)]
        family, inference = sc.metrics(paths, 3)
        self.assertEqual(set(family), {"pbo", "spa", "reality_check"})
        self.assertTrue(all(0 <= v <= 1 for pair in inference for v in pair))
        row = dict(dsr=.95, bonferroni=.05, sides=15, max_abs_roster_corr=.49,
                   expectancies=[.03,.02,.01], overlap={"concordant": True})
        good = dict(pbo=.49, spa=.05, reality_check=.05)
        self.assertEqual(sc.gates(row, good), [])
        for k, v in dict(dsr=.949, bonferroni=.051, sides=14, max_abs_roster_corr=.5,
                         expectancies=[.1,.1,0]).items():
            self.assertTrue(sc.gates(dict(row, **{k:v}), good))
        for k, v in dict(pbo=.5, spa=.051, reality_check=.051).items():
            self.assertTrue(sc.gates(row, dict(good, **{k:v})))

    def test_interrupted_registration_consumed(self):
        with self.assertRaises(RuntimeError):
            with experiment(self.ledger, {"holdout":"frozen"}):
                raise RuntimeError
        with self.assertRaisesRegex(ValueError, "unresolved"):
            with experiment(self.ledger, {"holdout":"frozen"}):
                self.fail("reentered interrupted registration")

    def test_prior_holdout_cannot_become_validation(self):
        with experiment(self.ledger, dict(holdout="h1", sealed={"end": 80, "holdout_end": 100})):
            pass
        with self.assertRaisesRegex(ValueError, "previously sealed"):
            with experiment(self.ledger, dict(holdout="h2", projection={"start": 40, "end": 90})):
                self.fail("read sealed dates")

    def test_projected_roster_and_bad_overlap(self):
        meta = fixture(self.lake)
        refs = dict(active_ids=["a"], returns={"a": ["0.001","-0.003"]*20},
                    start=meta["validation"], end=meta["end"])
        meta["roster_sha256"] = identity(refs)
        (self.lake / (identity(refs)+".json")).write_bytes(encode(refs))
        other = self.root / "second"
        other_meta = fixture(other, "alpaca")
        other_meta["end"] += DAY
        meta["overlap_sha256"] = publish(other, other_meta)
        result = self.invoke(publish(self.lake, meta), "--alpaca-overlap-lake", other)
        self.assertEqual(result["venue"], "INVALID_OR_INCOMPLETE_OVERLAP")
        self.assertIsNotNone(result["candidates"][-1]["max_abs_roster_corr"])
        for row in result["candidates"]:
            self.assertIn("venue_concordance", row["failed_or_unproved"])

    def test_reject_parent_mismatch_and_reused_objects(self):
        meta = fixture(self.lake)
        changed = dict(meta, source_sha256="b"*64)
        self.assertIn("source catalog", self.invoke(publish(self.lake, changed), code=2)["reason"])
        meta["trainval"]["BTC/USD"] = meta["source_objects"]["ETH/USD"]
        self.assertIn("mixed source", self.invoke(publish(self.lake, meta), code=2)["reason"])

    def test_causal_tiered_round_trip(self):
        # One entry at the last open, flat price and mandatory same-bar exit.
        for symbol, bp in (("BTC/USD", 25), ("SOL/USD", 50)):
            p = dict(self.batch[0]["packet"], symbols=[symbol])
            bars = list(prices(22))
            bars[-1].update(o="1000", c="1000", known=bars[-1]["ts"]+DAY)
            for b in bars[:-1]:
                b["known"] = b["ts"]+DAY
            with patch.object(sc, "targets", return_value=[[0]]*21+[[10000]]):
                path = sc.replay(p, {symbol:bars}, bars[-1]["ts"])
            self.assertEqual(path["sides"], 2)
            for i, x in enumerate(path["days"][0], 1):
                self.assertAlmostEqual(x, (1-i*bp/10000)**2-1)
        p = gen.compile_rule(self.batch[-1]["packet"])
        panel = {s: [dict(r, symbol=s, known=r["ts"]+DAY) for r in prices(48, shift=j)]
                 for j, s in enumerate(UNIVERSE)}
        original = list(sc.targets(p, panel))
        panel["BTC/USD"][27].update(c="2000", h="2001")
        self.assertEqual(original[:28], list(sc.targets(p, panel))[:28])

    def test_small_sleeves_and_default_costs(self):
        crypto = gen.small_profile("coinbase", 2)
        self.assertEqual(crypto["assets"], ["BTC/USD", "ETH/USD"])
        self.assertEqual(crypto["shadow_research_only"], ["AVAX/USD", "LINK/USD", "LTC/USD", "SOL/USD"])
        self.assertEqual((crypto["entry_bps"], crypto["exit_bps"]), ([15, 30, 45], [25, 50, 75]))
        for symbol in UNIVERSE:
            self.assertEqual(gen.cost(symbol), 25 if symbol in crypto["assets"] else 50)
        for k, assets in ((1, ["SPY"]), (2, ["ETHA", "GLD"])):
            doc = gen.small_manifest("alpaca-etf", k, assets)
            self.assertEqual(doc["profile_sha256"], identity(doc["profile"]))
            self.assertEqual(doc["sleeves"], [dict(symbol=s, budget_usd=str(450//k)) for s in assets])
            self.assertTrue(doc["profile"]["tier3_locked"])
            self.assertTrue(doc["profile"]["research_only"])
            self.assertNotIn("rules", doc)
        for k, assets in ((0, []), (True, []), (3, []), (1, ["BTC/USD", "ETH/USD"]),
                          (2, ["BTC/USD"]*2), (2, ["SOL/USD"]), (2, ["IBIT"])):
            with self.assertRaises(ValueError):
                gen.small_manifest("coinbase", k, assets)

    def test_small_account_exact_thresholds(self):
        from fractions import Fraction as F

        etf = gen.small_profile("alpaca-etf", 1)
        crypto = gen.small_profile("coinbase", 1)
        self.assertEqual(etf["min_hold_sessions"], 1)
        self.assertEqual(etf["entry_bps"], [5, 10, 15])
        self.assertEqual(etf["exit_bps"], [5, 10, 15])
        hurdle = F(10150, 10000) * F(10030, 9950)
        year = 365*DAY
        times = [i*DAY for i in range(1, 62)]

        def assess(profile, count, ratio, duration=year):
            trades = [(t, ratio) for t in times[:count]]
            return sc._small_hurdles(profile, trades, times[:count], 0, duration)

        boundary = assess(crypto, 30, hurdle)
        self.assertEqual(boundary["failed_or_unproved"], [])
        self.assertEqual(boundary["mean_net_bps"][1], "150")
        self.assertEqual(assess(crypto, 31, hurdle)["failed_or_unproved"], ["round_trips"])
        self.assertEqual(assess(crypto, 31, hurdle, 2*year)["failed_or_unproved"], ["round_trips"])
        self.assertEqual(assess(crypto, 30, hurdle-F(1, 10**18))["failed_or_unproved"], ["net_bps_2x"])
        self.assertEqual(assess(etf, 60, hurdle)["failed_or_unproved"], [])
        self.assertEqual(assess(etf, 61, hurdle)["failed_or_unproved"], ["switches"])
        self.assertEqual(assess(etf, 31, hurdle, year//2)["failed_or_unproved"], ["switches"])
        self.assertEqual(assess(etf, 1, F(10015, 9985))["failed_or_unproved"], ["cost_stress"])
        self.assertEqual(assess(crypto, 0, hurdle)["failed_or_unproved"], ["no_completed_trades"])

    def test_long_exact_mean_is_bounded_for_reporting(self):
        from fractions import Fraction as F

        trades = [(i*DAY, F(10**18+5, 10**18+i)) for i in range(365)]
        result = sc._small_hurdles(gen.small_profile("coinbase", 1), trades, [], 0, 365*DAY)
        self.assertIn("round_trips", result["failed_or_unproved"])
        self.assertIn("cost_stress", result["failed_or_unproved"])
        self.assertTrue(all(len(mean) < 20 for mean in result["mean_net_bps"]))
        self.assertEqual(sc._report_bps(F(-1, 10**12)), "-0.00000001")

    def test_small_prior_close_overnight_and_rotation(self):
        from fractions import Fraction as F

        profile = gen.small_profile("alpaca-etf", 1)
        dates = [DAY*i for i in range(24)]
        panel = {s: [dict(o="10", c="10") for _ in dates] for s in profile["assets"]}
        panel["SPY"][20]["c"] = "11"
        panel["QQQ"][21]["c"] = "12"
        panel["SPY"][22]["o"] = "13"
        panel["QQQ"][23]["o"] = "9"
        panel["IBIT"][22]["c"] = "1000"  # no buy at the terminal mark
        trades, switches, selected = sc._small_trades(panel, dates, 21, profile)
        self.assertEqual(trades, [(dates[22], F(13, 10)), (dates[23], F(9, 10))])
        self.assertEqual(switches, dates[21:])
        self.assertEqual(selected, ["QQQ"])
        with self.assertRaises(ValueError):
            sc._small_trades(panel, dates, 23, profile)

    def test_small_crypto_screen_is_separate(self):
        meta = fixture(self.lake)
        pin = publish(self.lake, meta)
        report = sc.screen_small(self.lake, pin, "coinbase", 2)
        self.assertEqual(report["status"], "NOT_QUALIFIED")
        self.assertEqual(report["emitted"], 0)
        self.assertGreater(report["round_trips"], 0)
        self.assertEqual(len(report["mean_net_bps"]), 3)
        self.assertFalse(self.ledger.exists())
        self.assertFalse(self.inbox.exists())
        with self.assertRaises(ValueError):
            sc.screen_small(self.lake, pin, "alpaca")
        with self.assertRaises(ValueError):
            sc.screen_small(self.lake, pin, "alpaca-etf")

    def test_small_cash_reserve_after_costs_and_idle_slots(self):
        from fractions import Fraction as F

        for venue in ("alpaca-etf", "coinbase"):
            for k, budget in ((1, 450), (2, 225)):
                profile = gen.small_profile(venue, k)
                self.assertEqual(profile["starting_cash"], "500")
                self.assertEqual(profile["cash_reserve_usd"], "50")
                self.assertEqual(profile["deployable_usd"], "450")
                self.assertEqual(profile["sleeve_usd"], str(budget))
                for count in range(k+1):
                    doc = gen.small_manifest(venue, k, profile["assets"][:count])
                    self.assertEqual(doc["cash_usd"], str(500-count*budget))
                    for buy in profile["entry_bps"]:
                        notional = sc._entry_notional(profile, buy)
                        spent = notional + notional*F(buy, 10000)
                        self.assertLess(notional, budget)
                        self.assertEqual(spent, budget)
                        self.assertEqual(count*spent + F(doc["cash_usd"]), 500)
                        self.assertGreaterEqual(500-count*spent, 50)


class TrialIntegrity(unittest.TestCase):
    """Ledger-only fixtures. No projections or market data are opened."""

    def setUp(self):
        self.root = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.path = self.root / "screen.jsonl"
        self.head = self.root / "screen.jsonl.head"

    def registration(self, n, **kwargs):
        row = dict(batch_id=f"batch-{n}", trials=3, holdout=f"reserved-{n}",
                   projection=dict(start=10*n, end=10*n+5),
                   sealed=dict(end=10*n+5, holdout_end=10*n+8))
        return dict(row, **kwargs)

    def append(self, n, **kwargs):
        with experiment(self.path, self.registration(n, **kwargs)) as result:
            result.update(status="NOT_QUALIFIED", screening="NOT_SCORED")

    def rows(self):
        return list(map(decode, self.path.read_bytes().splitlines()))

    def counts(self):
        return [r["dsr_trials"] for r in decode(self.head.read_bytes())["batches"]]

    def test_counts_preregistered_exactly_once(self):
        self.append(1, trials=4)
        with experiment(self.path, self.registration(2, dsr_trials=7)) as report:
            self.assertEqual(self.counts(), [4, 7])
            self.assertEqual(decode(self.head.read_bytes())["sha256"], self.rows()[-1]["sha256"])
            report.update(trials=3, dsr_trials=7, batch_id="batch-2")
        self.append(3, trials=3)
        rows = self.rows()
        self.assertEqual(self.counts(), [4, 7, 10])
        self.assertEqual([r["data"]["trials"] for r in rows[::2]], [4, 3, 3])
        self.assertEqual(decode(self.head.read_bytes())["sha256"], rows[-1]["sha256"])
        self.assertEqual(self.head.stat().st_mode & 0o777, 0o600)

    def test_bad_counts_and_duplicate_batch_ids_cannot_reserve(self):
        self.append(1, family="family-A")
        before = self.path.read_bytes(), self.head.read_bytes()
        for change in (dict(batch_id="batch-1"), dict(family="family-A"),
                       dict(batch_id=""), dict(batch_id=" batch-2"), dict(batch_id=True),
                       dict(trials=0), dict(trials=-1), dict(trials=True), dict(trials="3"),
                       dict(dsr_trials=True), dict(dsr_trials=3), dict(dsr_trials=5),
                       dict(dsr_trials=7)):
            with self.subTest(change=change), self.assertRaises(ValueError):
                self.append(2, **change)
            self.assertEqual((self.path.read_bytes(), self.head.read_bytes()), before)
        self.append(2)

    def test_factory_family_is_the_default_batch_id(self):
        proposals = self.root / "cards.jsonl"
        batch = list(gen.grammar())
        batch[0]["requires"] = ["missing_feature"]
        proposals.write_bytes(b"".join(map(encode, batch)))
        candidates, missing, trials = gen.intake(proposals, None, 3)
        missing.append(dict(corpus_id="reference", missing=["other"]))
        family = identity(sorted(c["sha256"] for c in candidates) +
                          sorted(identity(row) for row in missing))
        data = self.registration(1, candidates=candidates, missing=missing,
                                 family=family, protocol="factory.v1")
        del data["batch_id"]
        self.assertEqual((len(candidates), len(missing), trials), (2, 2, 3))
        for count in (2, 4):
            with self.assertRaisesRegex(ValueError, "trial count"):
                with experiment(self.path, dict(data, trials=count)):
                    self.fail("screened the wrong family size")
        with experiment(self.path, data) as result:
            result.update(family_sha256=family)
        with self.assertRaisesRegex(ValueError, "duplicate batch"):
            with experiment(self.path, dict(data, holdout="other")):
                self.fail("renamed reservation bypassed family guard")
        self.assertEqual(self.counts(), [3])

    def test_complete_prefix_and_empty_rollbacks_are_rejected(self):
        self.append(1)
        prefix = self.path.read_bytes()
        self.append(2)
        original = self.path.read_bytes()
        head = self.head.read_bytes()
        for truncated in (prefix, b"", original[:-1], original[:-32]):
            self.path.write_bytes(truncated)
            with self.assertRaises(ValueError):
                self.append(3)
            self.assertEqual(self.path.read_bytes(), truncated)
            self.assertEqual(self.head.read_bytes(), head)
        self.path.write_bytes(original)
        self.head.unlink()
        with self.assertRaisesRegex(ValueError, "checkpoint"):
            self.append(3)
        self.assertEqual(self.path.read_bytes(), original)

    def test_rechained_inconsistent_history_never_advances(self):
        self.append(1)
        self.append(2)
        original = self.path.read_bytes()
        original_head = self.head.read_bytes()
        for field, value in (("total", 3), ("total", 7), ("batch", "batch-1"), ("trials", 2)):
            head = decode(original_head)
            rows = list(map(decode, original.splitlines()))
            if field == "batch":
                rows[2]["data"]["batch_id"] = value
            elif field == "trials":
                rows[2]["data"]["trials"] = value
            else:
                head["batches"][1]["dsr_trials"] = value
            previous = rows[1]["sha256"]
            for row in rows[2:]:
                row.pop("sha256")
                row["previous"] = previous
                if row["event"] == "RESULT":
                    row["registration"] = previous
                previous = row["sha256"] = identity(row)
            raw = b"".join(map(encode, rows))
            self.path.write_bytes(raw)
            head["sha256"] = previous
            self.head.write_bytes(encode(head))
            with self.subTest(field=field, value=value), self.assertRaisesRegex(ValueError, "checkpoint|duplicate"):
                self.append(3)
            self.assertEqual(self.path.read_bytes(), raw)

    def test_bad_result_burns_the_reserved_attempt(self):
        with self.assertRaisesRegex(ValueError, "trial count"):
            with experiment(self.path, self.registration(1)) as result:
                result.update(dsr_trials=2)
        self.assertEqual(self.counts(), [3])
        with self.assertRaisesRegex(ValueError, "unresolved"):
            self.append(2)

    def test_no_symlink_or_hardlink_checkpoint_replacement(self):
        self.append(1)
        before = self.path.read_bytes()
        target = self.root / "other"
        self.head.rename(target)
        saved = target.read_bytes()
        self.head.symlink_to(target)
        with self.assertRaises(OSError):
            self.append(2)
        self.head.unlink()
        self.head.hardlink_to(target)
        with self.assertRaises(ValueError):
            self.append(2)
        self.assertEqual(target.read_bytes(), saved)
        self.assertEqual(self.path.read_bytes(), before)

    def test_truncation_while_screening_cannot_commit_a_result(self):
        self.append(1)
        prefix = self.path.read_bytes()
        with self.assertRaisesRegex(ValueError, "changed during screen"):
            with experiment(self.path, self.registration(2)):
                self.path.write_bytes(prefix)
        self.assertEqual(self.path.read_bytes(), prefix)
        with self.assertRaisesRegex(ValueError, "truncation"):
            self.append(3)

    def test_checkpoint_failure_does_not_allow_a_fresh_attempt(self):
        with patch("research.factory.ledger.os.replace", side_effect=OSError("interrupted")):
            with self.assertRaises(OSError):
                self.append(1)
        self.assertEqual([row["event"] for row in self.rows()], ["REGISTER"])
        self.assertFalse(self.head.exists())
        with self.assertRaisesRegex(ValueError, "missing ledger checkpoint"):
            self.append(2)

    def test_caller_cannot_change_the_reserved_count_during_screening(self):
        data = self.registration(1)
        with self.assertRaisesRegex(ValueError, "trial count"):
            with experiment(self.path, data) as report:
                data["trials"] = 1
                report.update(trials=1)
        self.assertEqual([r["event"] for r in self.rows()], ["REGISTER"])
        self.assertEqual(self.counts(), [3])

    def test_family_can_span_distinct_projections_but_not_repeat_a_batch(self):
        self.append(1, family="family", projection_pin="first")
        self.append(2, family="family", projection_pin="second")
        with self.assertRaisesRegex(ValueError, "duplicate batch"):
            self.append(3, family="family", projection_pin="first")
        with self.assertRaisesRegex(ValueError, "duplicate batch"):
            self.append(4, batch_id="batch-1", family="different", projection_pin="third")
        self.assertEqual(self.counts(), [3, 6])
        self.assertEqual([len(row) for row in self.rows()], [4, 5, 4, 5])

    def test_more_screened_candidates_than_reserved_burns_attempt(self):
        with self.assertRaisesRegex(ValueError, "exceeds registered trial count"):
            with experiment(self.path, self.registration(1, trials=1)) as report:
                report.update(screening="SCORED", candidates=[{"sha256": "a"}, {"sha256": "b"}])
        self.assertEqual([r["event"] for r in self.rows()], ["REGISTER"])
        self.assertEqual(self.counts(), [1])
        with self.assertRaisesRegex(ValueError, "unresolved"):
            self.append(2)
