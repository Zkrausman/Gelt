"""Synthetic publications only. No host fleet, environment, broker or Go build."""
from contextlib import redirect_stderr, redirect_stdout
from datetime import timedelta
from decimal import localcontext
import hashlib
import io
import json
import os
from pathlib import Path
import stat
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from ops.fleet import stage2_readiness as brief
from ops.fleet.test_barbell_healthcheck import NOW, encoded, receipt, write
from ops.fleet.test_healthcheck_edges import export


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def make_daily(root):
    close = NOW.replace(minute=0)
    folder = root
    for name in ("state", "forward", f"close-{brief.seconds(close)}"):
        folder /= name
        folder.mkdir(mode=0o700)
    b = export()["Fleet"][0]
    b.update(mode="replay", Drawdown="0", bar_ts="2025-07-02T00:00:00Z")
    b["Legs"][0].update(Symbol="ETH/USD", Regime="synthetic")
    data = dict(Schema="gelt.synthetic.replay.v1", Source={"Mode": "replay"}, Fleet=[b])
    stamp = "2025-07-03T00:00:00Z"
    row = dict(ts_utc=stamp, strategy_id="fixture", from_stage="shadow_active", to_stage="shadow_active")
    snap = dict(schema="gelt.lifecycle.snapshot.v1", tier3_locked=True, mode="replay",
                generated_at=stamp, stages={"fixture": "shadow_active"}, allocations={},
                cash_reserve=1, recent_receipts=[row])
    write(folder/"fleet.export.json", encoded(data))
    write(folder/"snapshot.json", encoded(snap))
    write(folder/"routes.json", b'{"schema":"gelt.simulated.routes.v1","tier3_locked":true,'
          b'"owner_btc_floor":0.000207247,"inventory":{"BTC":0.000207247},"sleeves":{"fixture":'
          b'{"route":"ROUTE_SHADOW_ONLY","action":"HOLD","halt_new_entries":true,"weight":0,"positions":{}}}}')
    return folder


def make_books(root):
    forward, life = root/"barbell-forward", root/"barbell-lifecycle"
    forward.mkdir(mode=0o700)
    life.mkdir(mode=0o700)
    lock = dict(tier3_locked=True, route="ROUTE_SHADOW_ONLY", qualification="NOT_QUALIFIED")
    for capped, names, report in [(False, brief.health.BARBELL_NAMES, "barbell.lifecycle.json"),
                                  (True, brief.audit.CAPPED_NAMES, brief.audit.CAPPED_REPORT)]:
        books = []
        for i, name in enumerate(names):
            row = receipt(i)
            if capped:
                row.update(strategy="barbell500-lowvol-capped-core-"+row["mode"], drawdown_episodes=[],
                           equity="500.00", max_dd_pct="0.000000", etf_held="", crypto_held="")
            raw = encoded(row)
            write(forward/name, raw)
            books.append(dict(lock, receipt_sha256=sha(raw), mode=row["mode"], verified=True,
                              state="SHADOW", action="OBSERVE", transitions=[]))
        doc = dict(lock, schema="gelt.barbell.lifecycle.v1", books=books,
                   **{k: row[k] for k in brief.audit.GENERATION})
        write(life/report, encoded(doc)+b"\n")


def make_options(root):
    captures = root/"options-snapshots"
    folder = root/"options-audit"
    for path in (folder, captures):
        path.mkdir(mode=0o700)
    sessions, rows = [], []
    for day in (1, 2):
        date = f"2025-07-0{day}"
        at = date+"T19:45:01Z"
        long, short = "SPY250718C00100000", "SPY250718C00105000"
        raw = encoded(dict(utc_date=date, feed="indicative", quotes=[
            dict(symbol=long, bid="1.40", ask="1.50", timestamp=date+"T19:45:00Z"),
            dict(symbol=short, bid="1.00", ask="1.05", timestamp=date+"T19:45:00Z")]))
        digest = sha(raw)
        write(captures/(digest+".json"), raw)
        rows.append(f"{digest}.json={at}\n")
        event = dict(root="SPY", long=long, short=short, dte=18-day, action="OPEN" if day == 1 else "MARK",
                     long_price="1.5" if day == 1 else "1.4", short_price=1 if day == 1 else "1.05",
                     realized_usd="-1.31", unrealized_usd=-15, crossing_drag_usd="7.5" if day == 1 else 0)
        sessions.append(dict(at=at, snapshot_sha256=digest, events=[event]))
    tape = "".join(rows).encode()
    write(folder/"observed-at.txt", tape)
    stats = dict(captures=0, quotes=0, unverified_contract_quotes=0, rejected_zero=0, rejected_crossed=0,
                 rejected_stale=0, credit_candidates=0, debit_candidates=0, eligible_credit_pairs=0,
                 eligible_debit_pairs=0, median_spread_drag_bps=None, p90_spread_drag_bps=None)
    total = dict(stats, captures=2, quotes=4, debit_candidates=2, eligible_debit_pairs=2,
                 median_spread_drag_bps="4000/7", p90_spread_drag_bps="2000/3")
    write(folder/"options.audit.json", encoded(dict(
        tier3_locked=True, route="ROUTE_SHADOW_ONLY", options_live_unlock_usd="2500.00", feed="indicative",
        disclaimer="Indicative != OPRA", qualification="NOT_QUALIFIED", close_dte=2,
        contract_terms_status="VERIFIED_STANDARD_CONTRACTS", roots=dict(SPY=total, QQQ=stats, IBIT=stats),
        aggregate=total))+b"\n")
    raw = encoded(dict(brief.audit.LOCKS, tier3_locked=True, close_dte=2, fee_per_leg_contract="0.655",
                  initial_cash_usd=500, cash_usd="448.69", open_risk_usd="52.62", exit_reserve_usd="1.31",
                  fees_usd="1.31", realized_usd="-1.31", unrealized_usd=-15, equity_usd="483.69",
                  entry_debit_usd=50, crossing_drag_usd="7.5", crossing_drag_bps=1500, open_count=1,
                  closed_count=0, flattened_at_dte_2_count=0, unresolved_quote_holds=0,
                  skipped_roots=["IBIT", "QQQ"], input_sha256=sha(tape), sessions=sessions))
    for token in (b"0.655", b"448.69", b"52.62", b"1.31", b"-1.31", b"483.69", b"7.5", b"1.5", b"1.4", b"1.05"):
        raw = raw.replace(b'"'+token+b'"', token)
    write(folder/"options.ledger.json", raw+b"\n")
    for path in folder.iterdir():
        os.utime(path, (brief.seconds(NOW),)*2)


def synthetic_summary():
    return dict(schema="gelt.paper.rehearsal.v1", synthetic=True, tier3_locked=True,
                OwnerBTCFloor="0.000207247", planner="python_only", scenarios=[
        dict(name="healthy", equity="99999.75", virtual_equity="500.00", virtual_cash="500.00",
             breaker=False, unspent_cash="50.00", preflight="READY", health="HEALTHY",
             etf_usd="225.00", crypto_usd="225.00"),
        dict(name="loss", equity="99924.74", virtual_equity="424.99", virtual_cash="100.00",
             breaker=True, unspent_cash="100.00", preflight="BREAKER", health="BREAKER",
             loss_usd="-75.01", deferred="NYSE_CLOSED", btc_exit_qty="0.001995000",
             health_latch_on_recovery="BREAKER"),
        dict(name="missing_budget", equity="99999.75", virtual_equity=None,
             preflight="SLEEVE_REQUIRED", health="SLEEVE_REQUIRED")])


class Readiness(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.base = Path(tmp.name)
        self.root = self.base/"shadow"
        self.root.mkdir(mode=0o700)
        self.daily = make_daily(self.root)
        make_books(self.root)
        make_options(self.root)
        self.cap = self.root/"barbell-forward"/brief.audit.CAPPED_NAMES[1]
        self.life = self.root/"barbell-lifecycle"/brief.audit.CAPPED_REPORT
        self.ledger = self.root/"options-audit/options.ledger.json"
        self.summary = self.base/"rehearsal-summary.json"
        write(self.summary, encoded(synthetic_summary()))

    def check(self, passed=False, summary=None, now=NOW):
        result = brief.evaluate(self.root, summary, now)
        self.assertEqual(result["verdict"], "READINESS_PASS" if passed else "READINESS_HOLD", result)
        self.assertEqual(bool(result["reasons"]), not passed)
        return result

    def test_healthy_and_optional(self):
        with patch("socket.socket", side_effect=AssertionError), patch("subprocess.run", side_effect=AssertionError), \
             patch.object(Path, "home", side_effect=AssertionError), localcontext() as ctx:
            ctx.prec = 3
            self.assertEqual(self.check(True)["rehearsal"]["status"], "not_supplied")
            report = self.check(True, self.summary)
            self.assertEqual(ctx.prec, 3)
        self.assertEqual(report["barbell"]["invvol"]["delta_usd"], "-35.61")
        self.assertEqual(report["rehearsal"]["status"], "synthetic")
        self.assertEqual(report["options"]["options_live_unlock_usd"], "2500.00")
        self.assertFalse(report["activation"])

    def test_rehearsal_is_strict(self):
        raw = self.summary.read_bytes()
        for old, new in [(b"python_only", b"unknown"), (b"0.000207247", b"0.000207248"),
                         (b"true", b"1"), (b"424.99", b"425.00"), (b"BREAKER", b"READY"),
                         (b"0.001995000", b"0.002202247"), (b"SLEEVE_REQUIRED", b"PASS")]:
            write(self.summary, raw.replace(old, new))
            self.check(summary=self.summary)
        self.summary.unlink()
        self.check(summary=self.summary)
        self.summary.symlink_to(self.cap)
        self.check(summary=self.summary)

    def test_bad_or_absent_evidence(self):
        for path in (self.cap, self.life, self.ledger, self.daily/"routes.json",
                     next((self.root/"options-snapshots").iterdir())):
            raw, tick = path.read_bytes(), path.stat().st_mtime_ns
            path.unlink()
            self.check()
            path.symlink_to(self.summary)
            self.check()
            path.unlink()
            write(path, b"{}")
            self.check()
            write(path, raw)
            os.utime(path, ns=(tick, tick))
            path.chmod(0o640)
            self.check()
            path.chmod(0o600)
            self.check(True)

    def test_safety_and_accounting(self):
        for path, old, new in [
            (self.daily/"routes.json", b"0.000207247", b"0.000207246"),
            (self.daily/"routes.json", b'"positions":{}', b'"positions":{"BTC":0.000000001}'),
            (self.daily/"routes.json", b'"positions":{}', b'"positions":{"ETH":1}'),
            (self.daily/"routes.json", b'"positions":{}', b'"positions":{},"orders":[{}]'),
            (self.daily/"snapshot.json", b"true", b"false"),
            (self.daily/"fleet.export.json", b"21/2", b"22/2"),
            (self.cap, b"500.00", b"501.00"), (self.life, b"OBSERVE", b"COOLDOWN"),
            (self.life, b"2025-07-03", b"2025-07-02"), (self.ledger, b"2500.00", b"2000.00"),
            (self.ledger, b"448.69", b"448.70"), (self.ledger, b'"live_allocated":"0.00"', b'"live_allocated":"1.00"'),
            (self.ledger, b'"unresolved_quote_holds":0', b'"unresolved_quote_holds":1')]:
            raw, tick = path.read_bytes(), path.stat().st_mtime_ns
            self.assertIn(old, raw)
            write(path, raw.replace(old, new))
            os.utime(path, ns=(tick, tick))
            self.check()
            write(path, raw)
            os.utime(path, ns=(tick, tick))
        self.check(True)
        self.check(now=NOW+timedelta(days=1))
        os.utime(self.ledger, (brief.seconds(NOW)-6*86400,)*2)
        self.check()

    def test_frozen_inputs(self):
        original = brief.Evidence.verify
        def replace(evidence):
            self.cap.chmod(0o644)
            original(evidence)
        with patch.object(brief.Evidence, "verify", replace):
            self.assertIn("stable_publications.publication_changed", self.check()["reasons"])
        self.cap.chmod(0o600)
        current = self.daily.parent/"current"
        current.symlink_to(self.daily.name)
        self.assertIn("shadow.unexpected_current_pointer", self.check()["reasons"])
        current.unlink()
        self.check(True)
        audit = self.ledger.with_name("options.audit.json")
        raw = audit.read_bytes().replace(b"VERIFIED_STANDARD_CONTRACTS", b"UNVERIFIED_CONTRACT_TERMS")
        doc = json.loads(raw)
        for stats in (doc["roots"]["SPY"], doc["aggregate"]):
            stats["unverified_contract_quotes"] = 4
        write(audit, encoded(doc)+b"\n")
        os.utime(audit, (brief.seconds(NOW),)*2)
        self.assertIn("options.unverified_contract_terms", self.check()["reasons"])

    def test_hold_published_despite_synthetic_rehearsal(self):
        self.ledger.unlink()
        j, m = self.base/"held.json", self.base/"held.md"
        raw = self.invoke("--out-json", j, "--out-md", m, "--rehearsal", self.summary, code=1)
        self.assertEqual(j.read_bytes(), raw)
        self.assertEqual(json.loads(raw)["verdict"], "READINESS_HOLD")
        self.assertIn(b"options.missing_or_invalid", m.read_bytes())

    def invoke(self, *options, code=0):
        out, err = io.StringIO(), io.StringIO()
        with redirect_stdout(out), redirect_stderr(err):
            rc = brief.main(["--shadow-root", str(self.root), *map(str, options)], now=NOW)
        self.assertEqual(rc, code, (out.getvalue(), err.getvalue()))
        return out.getvalue().encode()

    def test_atomic_repeat_and_refusals(self):
        j, m = self.base/"brief.json", self.base/"brief.md"
        args = ["--out-json", j, "--out-md", m, "--rehearsal", self.summary]
        raw = self.invoke(*args)
        md = m.read_bytes()
        self.assertEqual(j.read_bytes(), raw)
        self.assertIn(b"synthetic", md)
        self.assertEqual(self.invoke(*args), raw)
        self.assertEqual(m.read_bytes(), md)
        for path in (j, m):
            self.assertEqual(path.stat().st_mode, stat.S_IFREG | 0o600)
        for bad in (self.cap, j, self.summary, self.base/".env", self.base/"../bad"):
            self.invoke("--out-json", j, "--out-md", bad, code=1)
            self.assertEqual(j.read_bytes(), raw)
        m.unlink()
        m.symlink_to(self.cap)
        self.invoke(*args, code=1)
        self.assertTrue(m.is_symlink())
        j.chmod(0o644)
        self.invoke("--out-json", j, code=1)

    def test_restricted_paths_and_cli(self):
        for name in (".env", "paper.env", "SEALED-HOLDOUT-test", "gelt-datalake", "../shadow"):
            with patch.object(brief.health, "publication_directory", side_effect=AssertionError):
                self.assertEqual(brief.evaluate(self.root/name, now=NOW)["verdict"], "READINESS_HOLD")
        j, m = self.base/"missing.json", self.base/"missing.md"
        result = subprocess.run([sys.executable, "-IS", brief.__file__, "--shadow-root", self.base/"missing",
                                 "--out-json", j, "--out-md", m], env={}, capture_output=True, timeout=10)
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertEqual(json.loads(result.stdout)["verdict"], "READINESS_HOLD")
        self.assertEqual(j.read_bytes(), result.stdout)
        self.assertIn(b"private_root.missing_or_invalid", m.read_bytes())
        self.assertEqual(result.stderr, b"")
