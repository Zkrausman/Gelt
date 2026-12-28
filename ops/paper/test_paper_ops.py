"""Only disposable local state and synthetic records. No service manager or account."""

from configparser import ConfigParser
from datetime import datetime, timezone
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
