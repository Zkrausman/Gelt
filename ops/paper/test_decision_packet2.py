"""Frozen synthetic reports. No account, planner executable or service access."""
from decimal import Decimal as D
import hashlib
import json
import os
from pathlib import Path
import stat
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

import decision_packet2 as packet
from ops.fleet import test_stage2_readiness as fixtures


def encode(obj):
    # Preserve the Go drag producer's unquoted finite decimals.
    if isinstance(obj, D):
        text = format(obj, "f")
        return text.rstrip("0").rstrip(".") if "." in text else text
    if isinstance(obj, dict):
        return "{" + ",".join(json.dumps(k)+":"+encode(v) for k, v in obj.items()) + "}"
    if isinstance(obj, list):
        return "[" + ",".join(map(encode, obj)) + "]"
    return json.dumps(obj)


def write(path, doc):
    raw = doc if isinstance(doc, bytes) else (encode(doc)+"\n").encode()
    path.write_bytes(raw)
    path.chmod(0o600)
    return hashlib.sha256(raw).hexdigest()


def soak():
    def stats(n, median, high, fee):
        return dict(matched_fills=n, median_drift_bps=f"{median}.000000000000",
                    p95_drift_bps=f"{high}.000000000000", max_drift_bps=f"{high}.000000000000",
                    fee_delta_bps=f"{fee}.000000000000")
    return dict(stats(2, 10, 12, 1), verdict="PASS", min_fills=2, tier3_locked=True, btc_floor_held=True,
                unmatched_paper=0, unmatched_shadow=0, partial_fills=0, rejected=0,
                by_sleeve=dict(crypto=stats(1, 8, 8, 2), etf=stats(1, 12, 12, -1)),
                by_side=dict(buy=stats(1, 8, 8, 2), sell=stats(1, 12, 12, -1)))


def drag(base=1):
    floor = D("0.000207247")
    tiers = []
    for i in (1, 2, 3):
        bps = base*i
        bars = []
        for minute, sign in enumerate((1, -1)):
            def trade(mid, qty):
                return dict(status="FILLED", side="buy" if sign == 1 else "sell", mid_usd=mid,
                            price_usd=mid*(1+sign*bps*D("0.0001")), filled_qty=qty, fee_usd=0,
                            drift_bps=bps, strategy_units=qty if sign == 1 else 0)
            btc = trade(100000, D("0.001"))
            equity = 500 - (minute+1)*bps*D("0.02")
            bars.append(dict(ts_utc=f"2025-07-02T14:0{minute}:00Z", etf=trade(100, 1), crypto=btc,
                             cash_usd=equity-(200 if sign == 1 else 0), equity_usd=equity,
                             inventory_btc=floor+btc["strategy_units"], halted=False))
        tiers.append(dict(spread_multiplier=i, fills=4, partial=0, deferred=0, breaker_trips=0,
                          median_drift_bps=bps, p95_drift_bps=bps, max_drift_bps=bps, within_10bps_kpi=True,
                          spread_drag_usd=bps*D("0.04"), fees_usd=0, total_drag_usd=bps*D("0.04"), bars=bars))
    return dict(schema="gelt.execsim.barbell_drag.v1", tier3_locked=True, owner_btc_floor=floor, tiers=tiers)


class Packet(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.base = Path(tmp.name)
        self.root, self.out = self.base/"input", self.base/"output"
        for p in (self.root, self.out):
            p.mkdir(mode=0o700)
        self.json = self.out/"owner-decision-packet2.json"
        self.md = self.out/"owner-decision-packet2.md"
        sample = fixtures.Readiness()
        self.addCleanup(sample.doCleanups)
        sample.setUp()
        report = fixtures.brief.evaluate(sample.root, sample.summary, fixtures.NOW)
        self.docs = dict(readiness=report, rehearsal=json.loads(sample.summary.read_bytes()),
                         soak=soak(), drag=drag())
        self.paths = {k: self.root/name for k, name in packet.FILES.items()}
        self.manifest = dict(schema="gelt.paper.packet2.inputs.v1", synthetic=True, tier3_locked=True,
                             as_of_utc="2025-07-03T00:15:00Z", route="ROUTE_SHADOW_ONLY",
                             OwnerBTCFloor="0.000207247", breaker_usd="425.00", sha256={})
        self.bind()

    def bind(self):
        for key, path in self.paths.items():
            self.manifest["sha256"][path.name] = write(path, self.docs[key])
        self.pin = write(self.root/packet.MANIFEST, self.manifest)

    def invoke(self, expected="HOLD", root=None, out=None):
        cmd = [sys.executable, "-IS", packet.__file__, "--evidence-dir", root or self.root,
               "--out-dir", out or self.out, "--manifest-sha256", self.pin]
        p = subprocess.run(cmd, env={}, cwd=self.base, capture_output=True, timeout=10)
        self.assertEqual(p.stderr, b"")
        self.assertEqual(p.returncode, int(expected == "HOLD"), p.stdout)
        result = json.loads(p.stdout)
        self.assertEqual(result["verdict"], expected, result["gates"])
        self.assertFalse(result["activation"])
        self.assertEqual(result["signoff"]["status"], "UNSIGNED")
        self.assertFalse(list(self.base.rglob("OWNER_APPROVED")))
        if "publication" not in result["gates"]:
            self.assertEqual(p.stdout, self.json.read_bytes())
            self.assertIn(expected, self.md.read_text())
        return result

    def test_cli_repeatable_private_read_only(self):
        def frozen():
            return {p: (p.stat().st_ctime_ns, p.read_bytes()) for p in self.root.iterdir()}
        before = frozen()
        result = self.invoke("PASS")
        self.assertEqual(result["sha256"], dict(self.manifest["sha256"], **{packet.MANIFEST: self.pin}))
        self.assertEqual(result["metrics"]["drag"]["median_bps_1x_2x_3x"], ["1", "2", "3"])
        first = self.json.read_bytes(), self.md.read_bytes()
        for value in (self.pin, "GTC", "0.000207247", "10 bps", "$425", "unsigned", "[ ]"):
            self.assertIn(value, self.md.read_text())
        self.invoke("PASS")
        self.assertEqual(first, (self.json.read_bytes(), self.md.read_bytes()))
        self.assertEqual(frozen(), before)
        self.assertEqual(set(self.out.iterdir()), {self.json, self.md})
        for p in self.out.iterdir():
            self.assertEqual(p.stat().st_mode, stat.S_IFREG | 0o600)
        with patch("socket.socket", side_effect=AssertionError), patch("subprocess.run", side_effect=AssertionError), \
                patch.object(Path, "home", side_effect=AssertionError):
            self.assertEqual(packet.evaluate(self.root, self.pin)["verdict"], "PASS")

    def test_cli_missing_or_unbound(self):
        for key, path in self.paths.items():
            path.unlink()
            self.assertIsNone(self.invoke()["sha256"][path.name])
            self.bind()
            write(path, path.read_bytes()+b" ")
            self.assertEqual(self.invoke()["gates"][key]["reason"], "sha256_mismatch")
            self.bind()
        self.pin = "0"*64
        self.assertEqual(self.invoke()["gates"]["manifest"]["reason"], "sha256_mismatch")
        (self.root/packet.MANIFEST).unlink()
        self.invoke()
        self.invoke(root=self.base/"missing")

    def test_cli_unsafe_paths_and_output(self):
        source = self.paths["rehearsal"]
        other = self.base/"copy"
        source.rename(other)
        source.symlink_to(other)
        self.invoke()
        source.unlink()
        os.mkfifo(source, 0o600)
        self.invoke()
        source.unlink()
        source.hardlink_to(other)
        self.invoke()
        source.unlink()
        other.rename(source)
        source.chmod(0o644)
        self.invoke()
        source.chmod(0o600)
        link = self.base/"alias"
        link.symlink_to(self.root)
        self.invoke(root=link)
        self.invoke(root=self.root/".."/"input")
        self.invoke(out=self.root)
        self.invoke("PASS")
        first = self.json.read_bytes()
        self.md.unlink()
        self.md.symlink_to(source)
        self.invoke()
        self.assertEqual(first, self.json.read_bytes())
        self.assertTrue(self.md.is_symlink())
        self.json.chmod(0o644)
        self.invoke()

    def test_rehashed_failures(self):
        r, h, s, d = (self.docs[k] for k in ("readiness", "rehearsal", "soak", "drag"))
        t = d["tiers"][2]
        bar = t["bars"][0]
        for row, key, bad in [
            (self.manifest, "route", "ROUTE_LIVE"), (self.manifest, "tier3_locked", 1),
            (self.manifest, "OwnerBTCFloor", "0.000207248"), (self.manifest, "breaker_usd", "424.99"),
            (self.manifest, "as_of_utc", "2025-07-04T00:15:00Z"), (self.manifest, "synthetic", False),
            (r, "activation", True), (r["checks"], "options", False), (r["healthcheck"], "shadow", 1),
            (r["shadow"], "owner_btc_floor", "0"), (r["options"], "live_allocated", "1.00"),
            (r["barbell"]["fixed"], "capped_core_usd", "425.00"), (r, "verdict", "READINESS_HOLD"),
            (h, "OwnerBTCFloor", "0.000207246"), (h, "planner", "external_dry_run"),
            (h["scenarios"][1], "breaker", False), (h["scenarios"][1], "virtual_equity", "425.00"),
            (s, "verdict", "INSUFFICIENT_EVIDENCE"), (s, "btc_floor_held", False),
            (s, "partial_fills", 1), (s, "min_fills", 3), (s, "unmatched_paper", 1),
            (s, "median_drift_bps", "10.000000000001"), (s["by_side"]["sell"], "matched_fills", True),
            (d, "tier3_locked", False), (d, "owner_btc_floor", D("0.000207246")),
            (d, "tiers", d["tiers"][:2]), (t, "within_10bps_kpi", False),
            (t, "median_drift_bps", D("10.0000000000001")), (t, "breaker_trips", 1),
            (t, "total_drag_usd", 0), (bar, "equity_usd", 425), (bar, "cash_usd", 50),
            (bar, "inventory_btc", D("0.000207247")), (bar, "halted", True),
            (bar["crypto"], "drift_bps", 0), (bar["etf"], "strategy_units", 0),
        ]:
            with self.subTest(field=key, value=bad):
                original, row[key] = row[key], bad
                self.bind()
                result = packet.evaluate(self.root, self.pin)
                self.assertEqual(result["verdict"], "HOLD")
                row[key] = original
        self.bind()
        self.invoke("PASS")

    def test_cli_rehashed_malformed_and_bad_kpi(self):
        path = self.paths["soak"]
        for raw in (b"{}", b'{"verdict":"PASS","verdict":"FAIL"}', b'{"n":NaN}', b"null", b"\xff"):
            self.manifest["sha256"][path.name] = write(path, raw)
            self.pin = write(self.root/packet.MANIFEST, self.manifest)
            self.invoke()
        self.docs["drag"]["tiers"][1]["within_10bps_kpi"] = False
        self.bind()
        self.assertEqual(self.invoke()["gates"]["drag"]["verdict"], "HOLD")

    def test_pooled_median_must_fit_both_partitions(self):
        s = self.docs["soak"]
        def group(n, median, high):
            return dict(matched_fills=n, median_drift_bps=f"{median}.000000000000",
                        p95_drift_bps=f"{high}.000000000000", max_drift_bps=f"{high}.000000000000",
                        fee_delta_bps="0.000000000000")
        s.update(group(3, 10, 100), by_sleeve=dict(crypto=group(1, 0, 0), etf=group(2, 55, 100)),
                 by_side=dict(buy=group(1, 0, 0), sell=group(2, 55, 100)))
        self.bind()
        self.invoke("PASS")  # 0, 10, 100
        for key, name in (("by_sleeve", "etf"), ("by_side", "sell")):
            s[key][name] = group(2, 100, 100)
            self.bind()
            self.assertEqual(self.invoke()["gates"]["soak"]["reason"], "soak_median")
            s[key][name] = group(2, 55, 100)

    def test_pooled_p95_must_fit_both_partitions(self):
        s = self.docs["soak"]
        def group(n, p95):
            return dict(matched_fills=n, median_drift_bps="0.000000000000",
                        p95_drift_bps=f"{p95}.000000000000", max_drift_bps="100.000000000000",
                        fee_delta_bps="0.000000000000")
        s.update(group(40, 0), by_sleeve=dict(crypto=group(20, 100), etf=group(20, 100)),
                 by_side=dict(buy=group(20, 100), sell=group(20, 100)))
        self.bind()
        self.assertEqual(self.invoke()["gates"]["soak"]["reason"], "soak_p95")
        # Rank 38 of 40 is 100 with three high fills and 0 with only two.
        s.update(group(40, 100))
        for key in ("by_sleeve", "by_side"):
            first, second = s[key]
            s[key][first] = group(20, 0)
            self.bind()
            self.invoke("PASS")
            s[key][second] = group(20, 0)
            self.bind()
            self.assertEqual(self.invoke()["gates"]["soak"]["reason"], "soak_p95")
            s[key][second] = group(20, 100)

    def test_cli_replay_overrides_false_pass(self):
        # A $0.10 fee on each $100 execution is exactly the inclusive threshold.
        self.docs["drag"] = drag(0)
        for tier in self.docs["drag"]["tiers"]:
            tier.update(median_drift_bps=10, p95_drift_bps=10, max_drift_bps=10,
                        fees_usd=D("0.4"), total_drag_usd=D("0.4"))
            for i, bar in enumerate(tier["bars"], 1):
                for leg in ("etf", "crypto"):
                    bar[leg].update(fee_usd=D("0.1"), drift_bps=10)
                bar["cash_usd"] -= D("0.2")*i
                bar["equity_usd"] -= D("0.2")*i
        self.bind()
        self.invoke("PASS")
        self.docs["drag"] = drag(4)  # 3x is 12 bps even though the producer flag says true.
        self.bind()
        self.assertEqual(self.invoke()["gates"]["drag"]["reason"], "drag_statistics")
        self.docs["drag"] = drag()
        self.docs["drag"]["tiers"][2] = drag(2)["tiers"][2]
        self.bind()
        self.assertEqual(self.invoke()["gates"]["drag"]["reason"], "mixed_drag_quotes")
        self.docs["drag"] = drag()
        self.docs["drag"]["tiers"][0]["bars"][1]["etf"]["mid_usd"] = 25
        self.bind()
        self.assertEqual(self.invoke()["gates"]["drag"]["reason"], "breaker_open")
        self.docs["drag"] = drag()
        for tier in self.docs["drag"]["tiers"]:
            tier["bars"][0]["ts_utc"] = "2025-07-02T13:29:59Z"
        self.bind()
        self.assertEqual(self.invoke()["gates"]["drag"]["reason"], "etf_session")

    def test_changed_during_read(self):
        original = packet.stage.Evidence.verify
        def change(e):
            self.paths["readiness"].chmod(0o644)
            original(e)
        with patch.object(packet.stage.Evidence, "verify", change):
            result = packet.evaluate(self.root, self.pin)
        self.assertEqual(result["gates"]["stable_inputs"]["verdict"], "HOLD")
        self.assertEqual(result["verdict"], "HOLD")
