"""Only disposable local state and synthetic records. No service manager or account."""

from configparser import ConfigParser
from datetime import datetime, timezone
from decimal import localcontext
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

import healthcheck
import preflight


HERE = Path(__file__).resolve().parent
SECRET = "SYNTHETIC_PRIVATE_VALUE_806"
KEY = "bb-" + "1" * 40
ORIGIN = "https://paper-api.alpaca.markets"


def sha(data):
    return hashlib.sha256(data).hexdigest()


def stamp(now):
    return datetime.fromtimestamp(now, timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def encode(obj):
    return json.dumps(obj, separators=(",", ":")).encode()


def put(path, value):
    path.write_bytes(value if isinstance(value, bytes) else encode(value))
    path.chmod(0o600)


class PaperOps(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.base = Path(tmp.name)
        self.state = self.base / "state"
        self.journal = self.state / "journal"
        self.state.mkdir(mode=0o700)
        self.journal.mkdir(mode=0o700)
        self.args = ["--state-dir", str(self.state)]
        self.now = int(datetime.now(timezone.utc).timestamp())
        self.manifest = dict(origin=ORIGIN, tier3_locked=True, route="ROUTE_SHADOW_ONLY",
                             OwnerBTCFloor="0.000207247")
        self.marker = dict(packet="SUPERVISED_PAPER_SOAK_2", approved_at=stamp(self.now - 60),
                           expires_at=stamp(self.now + 600))
        self.meta = dict(tier3_locked=True, breaker_latched=False, heartbeat_utc=stamp(self.now),
                         claims_utc=stamp(self.now), drift_utc=stamp(self.now))
        self.order = dict(client_order_id=KEY, symbol="GLD", side="buy", type="market",
                          time_in_force="day", notional="225.00")
        self.claim = self.journal / (KEY + ".json")
        self.sleeve = self.journal / "etf-buy.json"
        put(self.claim, self.order)
        put(self.sleeve, self.order)
        self.fill = dict(idempotency_key=KEY, symbol="GLD", side="buy", fill_bps="9",
                         abs_fill_bps="9", fee_bps="1", abs_fee_bps="1", slippage_bps="10",
                         abs_slippage_bps="10")
        self.drift = dict(fail_closed=False, threshold_bps="10.000000000000",
                          median_abs_drift_bps="10", matched=1, unmatched_shadow=0, fills=[self.fill])
        self.inputs(self.now)
        self.publish()

    def inputs(self, now):
        bar = now // 86400 * 86400
        self.receipt = dict(schema="gelt.barbell.forward.v1", crypto_tape_sha256="1"*64,
                            etf_tape_sha256="2"*64, strategy="barbell500-volcap-lowvol-invvol",
                            mode="invvol", state="active", as_of=stamp(bar), tier3_locked=True,
                            route="ROUTE_SHADOW_ONLY", status="NOT_QUALIFIED", equity="500.00",
                            reserve_cash="50.00", etf_cap="225.00", crypto_cap="225.00",
                            max_dd_pct="0.000000", breaker_trips=0, etf_held="GLD", crypto_held="BTC/USD",
                            bars_processed=90, etf_bars_processed=60, crypto_first_date=stamp(bar-90*86400),
                            etf_first_date="2025-04-04T00:00:00Z", drawdown_episodes=[])
        self.snapshot = dict(at=stamp(now), equity="500.00", free_cash="50.00", positions=[])

    def publish(self):
        # Recompute all hashes so structurally bad but consistently hashed data is tested too.
        put(self.state / "paper.env", b"")
        for name, obj in (("receipt", self.receipt), ("snapshot", self.snapshot)):
            put(self.state / (name + ".json"), obj)
            self.manifest[name + "_sha256"] = sha(encode(obj))
        put(self.state / "manifest.json", self.manifest)
        self.meta["manifest_sha256"] = self.marker["manifest_sha256"] = sha(encode(self.manifest))
        put(self.state / "OWNER_APPROVED", self.marker)
        put(self.state / "drift.json", self.drift)
        self.meta["drift_sha256"] = sha(encode(self.drift))
        inventory = "".join(f"{p.name} {sha(p.read_bytes())}\n" for p in sorted(self.journal.iterdir()))
        self.meta["journal_sha256"] = sha(inventory.encode())
        put(self.state / "journal.json", self.meta)
        for path in (self.state / "journal.json", self.state / "drift.json", *self.journal.iterdir()):
            os.utime(path, (self.now, self.now))

    def run_cli(self, health=False, extra=(), ok=True):
        script = HERE / ("healthcheck.py" if health else "preflight.py")
        result = subprocess.run([sys.executable, "-BES", script, *self.args, *extra],
                                cwd=self.base, env={}, capture_output=True, timeout=10)
        self.assertNotIn(SECRET.encode(), result.stdout + result.stderr)
        self.assertEqual(result.stderr, b"")
        self.assertEqual(result.returncode, 0 if ok else 1)
        data = json.loads(result.stdout)
        self.assertEqual(result.stdout, json.dumps(data, sort_keys=True, separators=(",", ":")).encode()+b"\n")
        self.assertIs(data["healthy" if health else "ready"], ok)
        return data.get("reason")

    def bad(self, health=True, reason=None):
        result = preflight.run(self.args, healthcheck.audit if health else None, self.now)
        self.assertIs(result["healthy" if health else "ready"], False)
        if reason:
            self.assertEqual(result["reason"], reason)

    def test_stage2_summary_needs_verified_reports_not_just_pins(self):
        out = self.base/"healthcheck.json"
        args = ["--stage2-summary", "--git-rev", "a"*40, "--morning-sha256", "b"*64,
                "--soak-sha256", "c"*64, "--manifest-sha256", "d"*64, "--out", out]
        cases = [args, args[:-2], args+args[1:3], args+["--state-dir", self.state]]
        for index in (2, 4, 6, 8):
            for invalid in (SECRET, "0"*len(args[index]), args[index].upper(), args[index][1:]):
                cases.append([*args[:index], invalid, *args[index+1:]])
        for case in cases:
            result = subprocess.run([sys.executable, "-BES", HERE/"healthcheck.py", *case],
                                    env={}, cwd=self.base, capture_output=True, timeout=10)
            self.assertEqual((result.returncode, result.stdout, result.stderr),
                             (1, b"", b"Synthetic Stage 2 summary refused\n"))
            self.assertFalse(out.exists())
        self.assertIsNone(self.run_cli(health=True))

    def mutate(self, obj, field, values, health=True):
        original = obj.copy()
        for value in values:
            with self.subTest(field=field, value=value):
                obj[field] = value
                self.publish()
                self.bad(health)
                obj.clear()
                obj.update(original)
        self.publish()

    def test_both_clis_read_only(self):
        def image():
            return {p: (p.read_bytes(), p.stat().st_ctime_ns) for p in self.state.rglob("*") if p.is_file()}
        before = image()
        self.run_cli()
        self.run_cli(extra=["--dry-run=true", "--require-approval"])
        self.run_cli(extra=["--dry-run=false"])
        self.run_cli(health=True)
        self.assertEqual(before, image())

    def test_marker_gate(self):
        (self.state / "OWNER_APPROVED").unlink()
        self.run_cli()
        for args in (["--dry-run=false"], ["--require-approval"], ["--dry-run=0"],
                     ["--dry-run=false", "--dry-run=true"], ["--dry-run=true"] * 2, [SECRET]):
            self.run_cli(extra=args, ok=False)
        self.run_cli(health=True, ok=False)
        self.mutate(self.marker, "packet", ["", "PACKET_1"])
        self.mutate(self.marker, "expires_at", [stamp(self.now), stamp(self.now+86401)])
        self.mutate(self.marker, "approved_at", [stamp(self.now+1), "2025-02-29T12:00:00Z"])
        put(self.state / "OWNER_APPROVED", dict(self.marker, manifest_sha256="0"*64))
        self.bad(False)

    def test_initial_unapproved_smoke_and_missing_files(self):
        for path in (self.state/"OWNER_APPROVED", self.state/"journal.json", self.state/"drift.json",
                     self.claim, self.sleeve):
            path.unlink()
        self.journal.rmdir()
        self.run_cli()
        self.run_cli(health=True, ok=False)
        for path in list(self.state.iterdir()):
            raw = path.read_bytes()
            path.unlink()
            self.bad(False)
            put(path, raw)

    def test_in_place_change_during_check(self):
        def changing(fd, now, manifest):
            healthcheck.audit(fd, now, manifest)
            put(self.sleeve, b"")
        self.assertEqual(preflight.run(self.args, changing, self.now),
                         {"healthy": False, "reason": "CHANGED"})

    def test_clean_directory_and_unsafe_paths(self):
        self.state.chmod(0o755)
        self.bad(False)
        self.state.chmod(0o700)
        put(self.state / SECRET, b"")
        self.run_cli(ok=False)
        (self.state / SECRET).unlink()
        alias = self.base / "alias"
        alias.symlink_to(self.state)
        parent = self.base / "parent"
        parent.symlink_to(self.base)
        for path in [alias, parent / "state", "relative", str(self.state)+"/../state"]:
            self.args[1] = str(path)
            self.bad(False)

    def test_private_modes_symlinks_and_hardlinks(self):
        for path in [*self.state.iterdir(), *self.journal.iterdir()]:
            with self.subTest(path=path.name):
                directory = path.is_dir()
                path.chmod(0o755 if directory else 0o644)
                self.bad()
                self.bad(False)
                path.chmod(0o700 if directory else 0o600)
                other = self.base / "other"
                path.rename(other)
                path.symlink_to(other)
                self.bad()
                self.bad(False)
                path.unlink()
                other.rename(path)
                if not directory:
                    other.hardlink_to(path)
                    self.bad()
                    other.unlink()

    def test_fifo_and_secret_refusal(self):
        path = self.state / "paper.env"
        put(path, ("TOKEN=" + SECRET).encode())
        self.run_cli(ok=False)
        path.unlink()
        os.mkfifo(path, 0o600)
        self.run_cli(ok=False)
        path.unlink()
        self.publish()
        put(self.state / "manifest.json", ("{" + SECRET).encode())
        self.run_cli(ok=False)
        self.run_cli(health=True, ok=False)

    def test_origins_and_immutable_policy(self):
        missing_paper_prefix = ORIGIN.replace("paper-", "", 1)
        self.mutate(self.manifest, "origin", [missing_paper_prefix, ORIGIN+"/v2", ORIGIN+"/",
                    ORIGIN+"@example.org", ORIGIN+":443", ORIGIN+"?"+SECRET, ORIGIN+".invalid",
                    "http://paper-api.alpaca.markets", None], False)
        for obj in (self.manifest, self.receipt):
            self.mutate(obj, "tier3_locked", [False, 1, "true", None], False)
            self.mutate(obj, "route", ["ROUTE_LIVE", "", None], False)
            self.mutate(obj, "endpoint", [missing_paper_prefix], False)
        self.mutate(self.manifest, "OwnerBTCFloor", ["0", "0.000207246", "0.000207248", 1], False)
        del self.manifest["OwnerBTCFloor"]
        self.publish()
        self.bad(False, "OWNER_FLOOR")

    def test_duplicate_unknown_and_changed_inputs(self):
        for name in ("manifest.json", "receipt.json", "snapshot.json", "journal.json", "drift.json"):
            path = self.state / name
            data = path.read_bytes()
            put(path, b'{"tier3_locked":false,"tier3_locked":true,' + data[1:])
            self.bad()
            put(path, data+b" " if name != "journal.json" else b'{"x":NaN}')
            self.bad()
            put(path, data)

    def test_account_bands_and_latch(self):
        self.snapshot.update(equity="425.01", free_cash="50.00")
        self.publish()
        self.run_cli(health=True)
        self.mutate(self.snapshot, "free_cash", ["49.99", "50.0", "NaN", 50, "-1.00"])
        for obj in (self.snapshot, self.receipt):
            self.mutate(obj, "equity", ["425.00", "424.99", "999.999", False])
        self.mutate(self.receipt, "state", ["breaker_halted", "warmup"])
        self.mutate(self.receipt, "breaker_trips", [1, False])
        self.mutate(self.receipt, "reserve_cash", ["49.99", "50.01"])
        self.mutate(self.meta, "breaker_latched", [True, 0, None])
        self.mutate(self.meta, "tier3_locked", [False, 1])

    def test_timestamps_and_freshness(self):
        self.mutate(self.receipt, "crypto_first_date", [stamp(self.now), stamp(self.now+1)], False)
        self.mutate(self.receipt, "etf_first_date", [stamp(self.now+86400)], False)
        self.mutate(self.receipt, "as_of", [stamp(self.now-86400), stamp(self.now+1)], False)
        for obj, key in [(self.snapshot, "at"), (self.meta, "heartbeat_utc"),
                         (self.meta, "claims_utc"), (self.meta, "drift_utc")]:
            self.mutate(obj, key, [stamp(self.now-301), stamp(self.now+1), "2025-02-29T00:00:00Z",
                                   "2025-01-01T24:00:00Z", "2025-01-01T00:00:00+00:00"])
        self.mutate(self.meta, "claims_utc", [stamp(self.now-61)])
        self.marker["approved_at"] = stamp(self.now-300)
        for field in ("heartbeat_utc", "claims_utc", "drift_utc"):
            self.meta[field] = stamp(self.now-300)
        self.publish()
        self.assertEqual(preflight.run(self.args, healthcheck.audit, self.now), {"healthy": True})
        for path in (self.claim, self.sleeve, self.state/"drift.json", self.state/"journal.json"):
            for delta in (-301, 1):
                os.utime(path, (self.now+delta,)*2)
                self.bad(reason="STALE_EVIDENCE")
            os.utime(path, (self.now,)*2)

    def test_torn_or_inconsistent_claims(self):
        for path in (self.claim, self.sleeve):
            for raw in (b"", b"{", b"{}", encode(dict(self.order, notional="0.00"))):
                put(path, raw)
                self.publish()
                self.bad()
            path.unlink()
            self.publish()
            self.bad()
            put(path, self.order)
        put(self.journal / "extra.tmp", b"incomplete")
        self.publish()
        self.bad()

    def test_journal_hash_and_order_identity(self):
        put(self.state / "journal.json", dict(self.meta, journal_sha256="0"*64))
        self.bad(reason="JOURNAL_HASH")
        for change in [dict(client_order_id=KEY+"a"), dict(time_in_force="gtc"),
                       dict(type="limit"), dict(notional="0.00"), dict(symbol="BTC/USD")]:
            for path in (self.claim, self.sleeve):
                put(path, dict(self.order, **change))
            self.publish()
            self.bad()

    def test_drift_threshold_and_rounded_breach(self):
        self.run_cli(health=True)
        self.drift.update(reason="SLIPPAGE_DRIFT", recommend_action="DEMOTE_SLIPPAGE_DRIFT")
        self.publish()
        self.bad(reason="SLIPPAGE_DRIFT")
        del self.drift["reason"], self.drift["recommend_action"]
        for value in ("10.000000000001", "11"):
            self.fill.update(fill_bps=value, abs_fill_bps=value, fee_bps="0", abs_fee_bps="0",
                             slippage_bps=value, abs_slippage_bps=value)
            self.publish()
            self.bad(reason="SLIPPAGE_DRIFT")
            self.drift["median_abs_drift_bps"] = value
            self.publish()
            self.assertEqual(self.run_cli(health=True, ok=False), "SLIPPAGE_DRIFT")

    def test_btc_sell_claims_preserve_owner_inventory(self):
        self.sleeve.unlink()
        sell = dict(client_order_id=KEY, symbol="BTC/USD", side="sell", type="market",
                    time_in_force="gtc", qty="0.000207247")
        put(self.claim, sell)
        self.fill.update(symbol="BTC/USD", side="sell")
        self.publish()
        self.bad(reason="OWNER_FLOOR")
        btc = dict(symbol="BTC/USD", qty="0.000207247", available="0.000207247",
                   price="50000.000000000")
        self.snapshot["positions"] = [btc]
        self.publish()
        self.bad(reason="OWNER_FLOOR")
        btc.update(qty="0.000414494", available="0.000414493")
        self.publish()
        self.bad(reason="OWNER_FLOOR")
        btc.update(available="0.000414494")
        self.publish()
        self.run_cli(health=True)
        key = "bb-" + "2" * 40
        put(self.journal / (key+".json"), dict(sell, client_order_id=key))
        self.drift.update(matched=2, fills=[self.fill, dict(self.fill, idempotency_key=key)])
        self.publish()
        self.bad(reason="OWNER_FLOOR")

    def test_even_median_and_unique_claim_match(self):
        key = "bb-" + "2" * 40
        sell = dict(client_order_id=key, symbol="ETH/USD", side="sell", type="market",
                    time_in_force="gtc", qty="1.000000000")
        put(self.journal / (key+".json"), sell)
        self.fill.update(fill_bps="7", abs_fill_bps="7", slippage_bps="8", abs_slippage_bps="8")
        other = dict(self.fill, idempotency_key=key, symbol="ETH/USD", side="sell", fill_bps="-13",
                     abs_fill_bps="13", slippage_bps="-12", abs_slippage_bps="12")
        self.drift.update(matched=2, fills=[other, self.fill])
        self.publish()
        self.run_cli(health=True)
        self.drift["fills"] = [other, other]
        self.publish()
        self.bad()

    def test_invalid_or_unmatched_drift(self):
        for key, values in [("matched", [True, 0, 2]), ("fail_closed", [True, 0]),
                            ("threshold_bps", ["11"]), ("unmatched_shadow", [-1]),
                            ("median_abs_drift_bps", ["9", "-1", "NaN", "1e1", 10])]:
            self.mutate(self.drift, key, values)
        for key in ("symbol", "side", "idempotency_key", "fee_bps", "abs_slippage_bps"):
            self.mutate(self.fill, key, ["other", "0"])
        self.mutate(self.drift, "fills", [[], [self.fill]*2])

    def test_fetch_preflight(self):
        self.state = self.base / "fetch"
        self.state.mkdir(mode=0o700)
        self.args[1] = str(self.state)
        flags = ["--fetch-snapshot"]
        manifest = dict(origin=ORIGIN, tier3_locked=True, route="ROUTE_SHADOW_ONLY",
                        OwnerBTCFloor="0.000207247", purpose="fetch-snapshot")
        put(self.state / "manifest.json", manifest)
        env = f"APCA_API_BASE_URL={ORIGIN}\nAPCA_API_KEY_ID=test\nAPCA_API_SECRET_KEY={SECRET}\n"
        put(self.state / "paper.env", env.encode())
        self.assertEqual(self.run_cli(extra=flags, ok=False), "APPROVAL_REQUIRED")
        put(self.state / "OWNER_APPROVED", dict(self.marker, manifest_sha256=sha(encode(manifest))))
        self.run_cli(extra=flags)
        self.run_cli(health=True, ok=False)
        self.run_cli(extra=flags + ["--dry-run=false"], ok=False)
        for bad in [env.replace(ORIGIN, ORIGIN+"/"), env.replace(SECRET, ""), env+env,
                    env.replace("paper-", ""), env+"EXTRA=1", env+"broken"]:
            put(self.state / "paper.env", bad.encode())
            self.run_cli(extra=flags, ok=False)

    def large_packet(self):
        self.snapshot.update(equity="99999.75", free_cash="99989.60", positions=[
            dict(symbol="BTC/USD", qty=preflight.FLOOR, available=preflight.FLOOR, price="100000.000000000")])
        self.budget = dict(initial_usd="500.00", realized_pnl_usd="0.00", fees_paid_usd="0.00", positions=[])
        self.budget_path = self.state / "sleeve-budget.json"
        self.claim.unlink()
        key = "bb-" + sha("|".join([self.receipt["as_of"], "etf", "GLD", "buy",
                                   sha(b"225.00")]).encode())[:40]
        self.order.update(client_order_id=key)
        self.fill.update(idempotency_key=key)
        self.claim = self.journal / (key + ".json")
        self.publish_budget()

    def publish_budget(self, raw=None):
        put(self.budget_path, self.budget if raw is None else raw)
        self.manifest["sleeve_budget_sha256"] = sha(self.budget_path.read_bytes())
        put(self.claim, self.order)
        put(self.sleeve, self.order)
        self.publish()

    def reject_both(self, reason=None):
        self.bad(False, reason)
        self.bad(True, reason)

    def test_large_account_requires_bound_budget(self):
        self.snapshot.update(equity="500.01")
        self.publish()
        self.reject_both("SLEEVE_REQUIRED")
        self.large_packet()
        self.run_cli()
        self.run_cli(health=True)
        self.budget.pop("initial_usd")
        self.publish_budget()
        self.run_cli(health=True)
        put(self.budget_path, encode(self.budget) + b" ")
        self.reject_both("SLEEVE_HASH")
        self.publish_budget()
        del self.manifest["sleeve_budget_sha256"]
        self.publish()
        self.reject_both()
        self.budget_path.unlink()
        self.reject_both("SLEEVE_REQUIRED")
        self.snapshot["sleeve_budget"] = self.budget
        self.publish()
        self.reject_both("SLEEVE_REQUIRED")

    def test_budget_private_file(self):
        self.large_packet()
        path = self.budget_path
        path.chmod(0o640)
        self.reject_both("UNSAFE_PATH")
        path.chmod(0o600)
        other = self.base / "alias"
        other.hardlink_to(path)
        self.reject_both("UNSAFE_PATH")
        path.unlink()
        path.symlink_to(other)
        self.reject_both("UNSAFE_PATH")
        path.unlink()
        os.mkfifo(path, 0o600)
        self.reject_both("UNSAFE_PATH")
        path.unlink()
        path.mkdir(mode=0o700)
        self.reject_both("UNSAFE_PATH")
        path.rmdir()
        self.publish_budget(encode(self.budget) + b" " * (4 << 20))
        self.reject_both()

    def test_budget_schema(self):
        self.large_packet()
        for key, values in [
            ("initial_usd", ["-1.00", "0.00", "500.01", "500.0", "0500.00", 500, None]),
            ("fees_paid_usd", ["-0.01", "-0.00", "0.0", "NaN", "1e-2", 0, True]),
            ("realized_pnl_usd", ["-500.01", "-0.00", "1/2", "0.0000000000000000001", 0]),
            ("positions", [None, {}, [None], [dict(symbol="BTC/USD", qty=preflight.FLOOR,
                                                cost_basis_usd="20.00")]]),
        ]:
            for value in values:
                with self.subTest(key=key, value=value):
                    self.publish_budget(encode(dict(self.budget, **{key: value})))
                    self.reject_both()
        raw = encode(self.budget)
        for bad in [b"", b"null", raw + b"{}", b'{"fees_paid_usd":"0.00",' + raw[1:],
                    encode(dict(self.budget, virtual_cash="500.00")),
                    encode(dict(reversed(list(self.budget.items())))),
                    raw.replace(b"500.00", b"500.0\\u0030")]:
            self.publish_budget(bad)
            self.reject_both()

    def test_budget_exact_stop_and_net_inventory(self):
        self.large_packet()
        self.snapshot.update(equity="99924.74")
        self.snapshot["positions"][0].update(qty="0.002202247", available="0.002202247")
        lot = dict(symbol="BTC/USD", qty="0.001995", cost_basis_usd="199.50")
        self.budget.update(realized_pnl_usd="-74.50", fees_paid_usd="0.50", positions=[lot])
        self.publish_budget()
        self.reject_both("BREAKER")
        self.budget.update(realized_pnl_usd="-74.499999999999999999")
        self.order.update(notional="175.50")
        self.publish_budget()
        self.run_cli()
        self.run_cli(health=True)
        for positions in [[], [lot, lot], [dict(lot, symbol="GLD")], [dict(lot, symbol="DOGE/USD")],
                          [dict(lot, qty="0.002202247")], [dict(lot, qty="0.0019950001")],
                          [dict(lot, cost_basis_usd="-1.00")], [dict(lot, cost_basis_usd="0.00")]]:
            self.publish_budget(encode(dict(self.budget, positions=positions)))
            self.reject_both()
        self.snapshot["positions"][0].update(qty="0.000207246", available="0.000207246")
        self.publish_budget()
        self.reject_both("OWNER_FLOOR")

    def test_budget_market_claim_cap_and_reserve(self):
        self.large_packet()
        for notional, reason in [("225.01", "CAP"), ("99.99", "ENTRY_FLOOR")]:
            self.order.update(notional=notional)
            self.publish_budget()
            self.bad(reason=reason)
        self.order.update(notional="225.00")
        self.snapshot.update(free_cash="224.99")
        self.publish_budget()
        self.bad(reason="RESERVE")
        self.snapshot.update(free_cash="99989.60")
        self.snapshot["positions"][0].update(qty="0.002457247", available="0.002457247")
        self.budget.update(realized_pnl_usd="-0.01", positions=[
            dict(symbol="BTC/USD", qty="0.00225", cost_basis_usd="225.00")])
        self.publish_budget()
        self.run_cli()
        self.bad(reason="RESERVE")
        self.budget.update(realized_pnl_usd="0.00")
        self.publish_budget()
        self.run_cli(health=True)
        self.snapshot.update(pending_buys=["GLD"])
        self.publish_budget()
        self.bad(reason="PENDING_BUY")

    def btc_claim(self, side, size, limit=None):
        """Bind one synthetic claim to the current snapshot, budget and fill."""
        self.claim.unlink()
        self.sleeve.unlink(missing_ok=True)
        held = side == "buy" or limit is not None
        self.receipt["crypto_held"] = "BTC/USD" if held else ""
        parts = [self.receipt["as_of"], "crypto", "BTC/USD", side, sha(b"225.00" if held else b"0.00")]
        if limit is not None:
            parts.extend(["limit", "gtc", size, limit])
            quote = dict(symbol="BTC/USD", ts_utc=self.snapshot["at"], bid="99.90", ask="100",
                         bid_size="10", ask_size="10")
            raw = encode(dict(max_age_ms=1000, quotes=[quote]))
            put(self.state / "quotes.json", raw)
            self.manifest["quotes_sha256"] = sha(raw)
        key = "bb-" + sha("|".join(parts).encode())[:40]
        self.claim = self.journal / (key + ".json")
        self.sleeve = self.journal / "crypto-buy.json"
        self.order = dict(client_order_id=key, symbol="BTC/USD", side=side,
                          type="market" if limit is None else "limit", time_in_force="gtc")
        if limit is not None:
            self.order.update(qty=size, limit_price=limit)
        elif side == "sell":
            self.order.update(qty=size)
        else:
            self.order.update(notional=size)
        self.fill.update(idempotency_key=key, symbol="BTC/USD", side=side)
        put(self.claim, self.order)
        if side == "buy":
            put(self.sleeve, self.order)
        put(self.budget_path, self.budget)
        self.manifest["sleeve_budget_sha256"] = sha(encode(self.budget))
        self.publish()

    def test_position_post_fee_sell_and_floor(self):
        self.large_packet()
        btc = self.snapshot["positions"][0]
        btc.update(qty="0.0022022470001", available="0.0022022470001", price="100000.000000001")
        lot = dict(symbol="BTC/USD", qty="0.0019950000001", cost_basis_usd="199.50")
        self.budget.update(fees_paid_usd="0.50", positions=[lot])
        self.btc_claim("sell", "0.001995000")
        self.run_cli()
        self.run_cli(health=True)
        lot["qty"] = "0.001995000000100001"
        self.btc_claim("sell", "0.001995000")
        self.reject_both("SLEEVE_INVENTORY")
        lot["qty"] = "0.0019950000001"
        for available in ("0.002202246", "0.002202246999999999"):
            btc["available"] = available
            self.btc_claim("sell", "0.001995000")
            self.run_cli()
            self.assertEqual(self.run_cli(health=True, ok=False), "OWNER_FLOOR")
            with localcontext() as ctx:
                ctx.prec = 6
                self.bad(reason="OWNER_FLOOR")
                self.assertEqual(ctx.prec, 6)
        btc["available"] = btc["qty"]
        self.btc_claim("sell", "0.001995001")
        self.bad(reason="OWNER_FLOOR")
        for size in ("0.0019950000001", "0.0019950000", "0.00199500"):
            self.btc_claim("sell", size)
            self.assertEqual(self.run_cli(health=True, ok=False), "INVALID_INPUT")
        self.btc_claim("sell", "0.001995000", "99.900000000")
        self.run_cli(health=True)
        for size, price in [("0.0019950000001", "99.900000000"), ("0.001995000", "99.9000000000")]:
            self.btc_claim("sell", size, price)
            self.bad(reason="INVALID_INPUT")

    def test_position_wire_boundaries(self):
        self.large_packet()
        btc = self.snapshot["positions"][0]
        btc.update(qty="1.000207247000000000", available="1.000207247000000000")
        lot = dict(symbol="BTC/USD", qty="1.0", cost_basis_usd="199.50")
        self.budget.update(positions=[lot])
        self.publish_budget()
        self.run_cli()
        self.run_cli(health=True)
        for row, field in [(btc, "qty"), (btc, "available"), (lot, "qty")]:
            original = row[field]
            whole, fraction = original.split(".")
            for value in (whole + "." + fraction.ljust(19, "0"),
                          "-0.000000000", "-1.0", "1e0", "NaN", "Inf", "00.1", "01.0",
                          "1", "1.", ".1", " 1.0", "1000000000000.0", 1, True, None):
                with self.subTest(ledger=row is lot, field=field, value=value):
                    row[field] = value
                    self.publish_budget()
                    self.reject_both("INVALID_INPUT")
            row[field] = original
        for row, field, invalid in [(btc, "available", "1.000207247000000001"),
                                    (btc, "price", "100000.0000000000"),
                                    (self.snapshot, "equity", "99999.750"),
                                    (self.receipt, "etf_cap", "225.000"),
                                    (self.receipt, "reserve_cash", "50.000"),
                                    (self.receipt, "max_dd_pct", "0.0000000")]:
            original = row[field]
            row[field] = invalid
            self.publish_budget()
            self.reject_both("INVALID_INPUT")
            row[field] = original

    def test_position_short_fraction_at_owner_floor(self):
        self.large_packet()
        btc = self.snapshot["positions"][0]
        lot = dict(symbol="BTC/USD", qty="0.0019950000001", cost_basis_usd="199.50")
        self.budget.update(fees_paid_usd="0.50", positions=[lot])
        btc.update(qty="0.0022022470001", price="100000.000000001")
        for available in ("0.00220224", "0.002202240"):
            btc["available"] = available
            self.btc_claim("sell", "0.001994993")
            self.run_cli()
            self.run_cli(health=True)
            self.btc_claim("sell", "0.001994994")
            self.bad(reason="OWNER_FLOOR")
        btc.update(qty="0.1", available="0.1")
        lot["qty"] = "0.099792753"
        self.btc_claim("sell", "0.099792753")
        self.run_cli()
        self.run_cli(health=True)

    def test_position_exact_mark_and_claim_exposure(self):
        self.large_packet()
        btc = self.snapshot["positions"][0]
        btc.update(qty="0.000207247000000001", available="0.000207247000000001", price="0.000000001")
        lot = dict(symbol="BTC/USD", qty="0.000000000000000001", cost_basis_usd="75.00")
        self.budget.update(positions=[lot])
        # Cash is exactly $425. The last 10^-27 USD keeps equity above
        # the breaker and puts an otherwise full-size buy over its cap.
        for size, limit, ok in [("224.99", None, True), ("225.00", None, False),
                                ("2.249900000", "100.000000000", True),
                                ("2.250000000", "100.000000000", False)]:
            self.btc_claim("buy", size, limit)
            self.run_cli()
            reason = self.run_cli(health=True, ok=ok)
            self.assertEqual(reason, None if ok else "CAP")

    def test_position_large_balance_exact_reconciliation(self):
        self.large_packet()
        btc = self.snapshot["positions"][0]
        btc.update(qty="999999999999.123456789123456789", available="999999999999.123456789123456789",
                   price="0.000000001")
        lot = dict(symbol="BTC/USD", qty="999999999999.123249542123456789", cost_basis_usd="200.00")
        self.budget.update(positions=[lot])
        self.publish_budget()
        self.run_cli()
        self.run_cli(health=True)
        btc["price"] = "999999999999.999999999"
        self.publish_budget()
        self.reject_both("INVALID_INPUT")

    def test_budget_two_limit_claims_share_cash(self):
        self.large_packet()
        self.claim.unlink()
        quotes = []
        fills = []
        for leg, symbol, qty, tif in [("etf", "GLD", "2.250000000", "day"),
                                      ("crypto", "BTC/USD", "2.250000000", "gtc")]:
            quotes.append(dict(symbol=symbol, ts_utc=self.snapshot["at"], bid="99.90",
                               ask="100", bid_size="10", ask_size="10"))
            price = "100.000000000"
            identity = "|".join([self.receipt["as_of"], leg, symbol, "buy",
                                 sha(b"225.00"), "limit", tif, qty, price])
            key = "bb-" + sha(identity.encode())[:40]
            order = dict(client_order_id=key, symbol=symbol, side="buy", type="limit",
                         time_in_force=tif, qty=qty, limit_price=price)
            put(self.journal / (key + ".json"), order)
            put(self.journal / (leg + "-buy.json"), order)
            fills.append(dict(self.fill, idempotency_key=key, symbol=symbol))
        self.drift.update(matched=2, fills=fills)
        book = dict(max_age_ms=1000, quotes=quotes)
        put(self.state / "quotes.json", book)
        self.manifest["quotes_sha256"] = sha(encode(book))
        self.publish()
        self.run_cli(health=True)
        self.budget.update(fees_paid_usd="0.000000000000000001")
        put(self.budget_path, self.budget)
        self.manifest["sleeve_budget_sha256"] = sha(encode(self.budget))
        self.publish()
        self.bad(reason="RESERVE")

    def test_capped_core_replay_to_healthcheck(self):
        # Published claims come from the compiled offline replay, with a frozen synthetic clock.
        binary = self.base / "planner"
        subprocess.run(["go", "build", "-buildvcs=false", "-p", "2", "-o", binary,
                        "./cmd/gelt-barbell-paper"], cwd=HERE.parents[1], check=True,
                       env={**{k: os.environ[k] for k in ("HOME", "PATH", "GOTOOLCHAIN", "GOCACHE", "GOTMPDIR")
                               if k in os.environ}, "GOPROXY": "off", "GOMAXPROCS": "2"})
        self.now = preflight.timestamp("2025-07-02T21:00:00Z")
        self.inputs(self.now)
        self.receipt.update(strategy=preflight.CAPPED, etf_cap="200.00", etf_held="", crypto_held="ETH/USD")
        self.snapshot.update(free_cash="500.00")
        self.marker.update(approved_at=stamp(self.now-60), expires_at=stamp(self.now+60))
        self.meta.update(heartbeat_utc=stamp(self.now), claims_utc=stamp(self.now), drift_utc=stamp(self.now))
        quote = dict(symbol="ETH/USD", ts_utc=stamp(self.now), bid="99.90", ask="100", bid_size="10", ask_size="10")

        def publish_book(bid):
            quote["bid"] = bid
            book = dict(max_age_ms=1000, quotes=[quote])
            put(self.state / "quotes.json", book)
            self.manifest["quotes_sha256"] = sha(encode(book))
            self.publish()

        def plan(*extra):
            return subprocess.check_output([binary, "--forward", "receipt.json", "--snapshot", "snapshot.json",
                                            "--quotes", "quotes.json", *extra], cwd=self.state, env={}, timeout=10)

        publish_book("99.90")
        order = json.loads(plan())["intents"][0]["order"]
        self.assertEqual((order["type"], order["qty"], order["limit_price"]), ("limit", "2.250000000", "100.000000000"))
        key = order["client_order_id"]
        replay = self.base / "replay"
        replay.mkdir(mode=0o700)
        replies = self.base / "replies.json"
        put(replies, [dict(url=ORIGIN+"/v2/orders:by_client_order_id?client_order_id="+key, status=404,
                           body=dict(code=40410000, message="order not found")),
                      dict(url=ORIGIN+"/v2/orders", status=200,
                           body=dict(client_order_id=key, symbol="ETH/USD", side="buy", status="new"))])
        self.assertIn(b"submitted", plan("--dry-run=false", "--mock-replies", replies, "--mock-journal", replay))
        self.claim.unlink()
        self.sleeve.unlink()
        sleeve = self.journal / "crypto-buy.json"
        for path in (self.journal / (key+".json"), sleeve):
            put(path, (replay / path.name).read_bytes())
        self.fill.update(symbol="ETH/USD", idempotency_key=key)
        self.publish()
        self.assertEqual(preflight.run(self.args, healthcheck.audit, self.now), {"healthy": True})
        # The compiled planner and both ops gates must agree on the
        # same claim even when the surrounding account has excess cash.
        self.snapshot.update(equity="99999.75", free_cash="99989.60")
        ledger = dict(realized_pnl_usd="0.00", fees_paid_usd="0.00", positions=[])
        sidecar = self.state / "sleeve-budget.json"
        put(sidecar, ledger)
        self.manifest["sleeve_budget_sha256"] = sha(encode(ledger))
        self.publish()
        large = json.loads(plan("--sleeve-budget", sidecar))
        self.assertEqual(large["sleeve_budget"]["virtual_equity"], "500.00")
        self.assertEqual(large["intents"][0]["order"], order)
        self.assertEqual(preflight.run(self.args, healthcheck.audit, self.now), {"healthy": True})
        ledger.update(realized_pnl_usd="-75.01")
        put(sidecar, ledger)
        self.manifest["sleeve_budget_sha256"] = sha(encode(ledger))
        self.publish()
        self.assertTrue(json.loads(plan("--sleeve-budget", sidecar))["breaker"])
        self.reject_both("BREAKER")
        del self.manifest["sleeve_budget_sha256"]
        sidecar.unlink()
        self.snapshot.update(equity="500.00")
        self.snapshot.update(free_cash="300.00", positions=[dict(
            symbol="ETH/USD", qty="2.000000000", available="2.000000000", price="100.000000000")])
        self.publish()
        self.assertEqual(json.loads(plan())["intents"][0]["order"]["qty"], "0.250000000")
        self.bad(reason="CAP")
        self.snapshot["positions"] = []
        self.snapshot["free_cash"] = "274.99"
        self.publish()
        self.bad(reason="RESERVE")
        self.snapshot["free_cash"] = "500.00"
        publish_book("99.75")
        self.assertEqual(json.loads(plan())["intents"][0]["deferred"], "SPREAD_SPIKE_VETO")
        self.bad(reason="SPREAD_SPIKE_VETO")
        publish_book("99.90")
        put(sleeve, b"{")
        self.publish()
        self.bad(reason="TORN_CLAIM")
        put(sleeve, order)
        self.fill.update(fill_bps="10", abs_fill_bps="10", slippage_bps="11", abs_slippage_bps="11")
        self.publish()
        self.bad(reason="SLIPPAGE_DRIFT")

    def test_collared_exit_requires_inventory(self):
        self.receipt.update(strategy=preflight.CAPPED, crypto_held="")
        self.snapshot["free_cash"] = "500.00"
        book = dict(max_age_ms=1000, quotes=[dict(symbol="ETH/USD", ts_utc=stamp(self.now),
                    bid="99.90", ask="100", bid_size="10", ask_size="10")])
        put(self.state / "quotes.json", book)
        self.manifest["quotes_sha256"] = sha(encode(book))
        self.sleeve.unlink()
        put(self.claim, dict(client_order_id=KEY, symbol="ETH/USD", side="sell", type="market",
                             time_in_force="gtc", qty="2.250000000"))
        self.fill.update(symbol="ETH/USD", side="sell")
        self.publish()
        self.bad(reason="INVENTORY_HELD")

    def test_uninstalled_units(self):
        def unit(ext):
            cfg = ConfigParser(interpolation=None)
            cfg.read(HERE / "systemd" / ("gelt-barbell-paper." + ext))
            self.assertNotIn("Install", cfg)
            self.assertEqual(dict(cfg["Unit"])["conditionpathexists"],
                             "%h/.local/state/gelt-barbell-paper/OWNER_APPROVED")
            return cfg
        self.assertEqual(dict(unit("timer")["Timer"]), {
            "oncalendar": "Mon..Fri *-*-* 10:00:00 America/New_York", "persistent": "false",
            "unit": "gelt-barbell-paper.service"})
        service = unit("service")["Service"]
        self.assertEqual(dict(service), {
            "type": "oneshot", "workingdirectory": "%h/.local/state/gelt-barbell-paper",
            "execstartpre": "/usr/bin/python3 -BES %h/.local/libexec/gelt-barbell-paper/preflight.py "
                            "--state-dir %h/.local/state/gelt-barbell-paper --dry-run=true --require-approval",
            "execstart": "/usr/bin/env -i %h/.local/libexec/gelt-barbell-paper/gelt-barbell-paper "
                         "--dry-run=true --forward receipt.json --snapshot snapshot.json",
            "umask": "0077", "nonewprivileges": "true", "privatetmp": "true", "privatenetwork": "true",
            "restrictaddressfamilies": "AF_UNIX", "protectsystem": "strict",
            "readwritepaths": "%h/.local/state/gelt-barbell-paper", "standardoutput": "null", "restart": "no"})
