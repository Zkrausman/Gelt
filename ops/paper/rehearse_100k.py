"""Offline Stage 2 rehearsal. Only generated packets enter the planning gates."""

import argparse
from contextlib import contextmanager
from decimal import Decimal as D, Inexact, localcontext
import json
import os
from pathlib import Path
import stat
import subprocess
import sys
import tempfile

import healthcheck
import preflight as gate


BAR = "2025-07-02T00:00:00Z"
OPEN = "2025-07-02T13:30:00Z"
CLOSE = "2025-07-02T20:00:00Z"
SUMMARY = "rehearsal-summary.json"
BTC = "BTC/USD"
FLOOR = D("0.000207247")
INITIAL = D("500.00")
ACCOUNT = D("99999.75")
RESERVE = D("50.00")
CAP = D("225.00")
STOP = D("425.00")


def encode(value):
    # The planner requires the original canonical field order.
    return json.dumps(value, separators=(",", ":"), allow_nan=False).encode()


def put(path, value, now):
    raw = value if isinstance(value, bytes) else encode(value)
    with os.fdopen(os.open(path, os.O_CREAT | os.O_EXCL | os.O_WRONLY | os.O_NOFOLLOW, 0o600), "wb") as f:
        os.fchmod(f.fileno(), 0o600)
        f.write(raw)
    os.utime(path, ns=(now * 10**9, now * 10**9))
    return gate.digest(raw)


def receipt():
    return dict(schema="gelt.barbell.forward.v1", crypto_tape_sha256="1"*64,
                etf_tape_sha256="2"*64, strategy=gate.CAPPED, mode="invvol",
                state="active", as_of=BAR, tier3_locked=True, route="ROUTE_SHADOW_ONLY",
                status="NOT_QUALIFIED", equity=str(INITIAL), reserve_cash=str(RESERVE),
                etf_cap=str(CAP), crypto_cap=str(CAP), max_dd_pct="0.000000",
                breaker_trips=0, etf_held="GLD", crypto_held=BTC, bars_processed=90,
                etf_bars_processed=60, crypto_first_date="2025-04-03T00:00:00Z",
                etf_first_date="2025-04-04T00:00:00Z", drawdown_episodes=[])


def cents(value):
    return str(value.quantize(D("0.01")))


def position(symbol, units, price):
    qty = str(units.quantize(D("0.000000001")))
    return dict(symbol=symbol, qty=qty, available=qty, price=str(price.quantize(D("0.000000001"))))


def account(held=False, recovered=False):
    """Keep owner inventory outside both the sleeve basis and its marked value."""
    mark = D("100000")
    cost = D("200.00") if held else D("0.00")
    fee = cost * D("0.0025")
    net = (cost - fee) / mark
    gold = D("200.00") if recovered else D("125.49")
    book, lots = [], []
    if held:
        book.append(position("GLD", D(1), gold))
        lots = [dict(symbol="GLD", qty="1.000000000", cost_basis_usd=cents(cost)),
                dict(symbol=BTC, qty=str(net), cost_basis_usd=cents(cost-fee))]
    book.append(position(BTC, FLOOR+net, mark))
    budget = dict(initial_usd=cents(INITIAL), realized_pnl_usd="0.00",
                  fees_paid_usd=cents(fee), positions=lots)
    basis = sum((D(lot["cost_basis_usd"]) for lot in lots), D(0))
    market = sum((D(lot["qty"])*D(row["price"]) for lot, row in zip(lots, book)), D(0))
    cash = INITIAL - basis - fee
    equity = cash + market
    delta = equity - INITIAL
    snapshot = dict(at=CLOSE if held else OPEN, equity=cents(ACCOUNT+delta),
                    free_cash=cents(D("99989.60")-cost*2), positions=book)
    balances = dict(initial_usd=cents(INITIAL), realized_pnl_usd="0.00", fees_paid_usd=cents(fee),
                    cost_basis_usd=cents(basis), market_value_usd=cents(market),
                    virtual_cash=cents(cash), virtual_equity=cents(equity))
    gate.check(gate.FLOOR == str(FLOOR) and D(book[-1]["available"])-net == FLOOR
               and D(book[-1]["qty"])-net == FLOOR and cash+market == equity
               and D(snapshot["free_cash"])+market-D("99989.60") == delta
               and 2*CAP+RESERVE == INITIAL, "CONSERVATION")
    return snapshot, budget, balances


def intent(symbol, stop):
    crypto = symbol == BTC
    sleeve = "crypto" if crypto else "etf"
    target = "0.00" if stop else str(CAP)
    item = dict(sleeve=sleeve, symbol=symbol, target_usd=target, priority_flatten=stop)
    if stop and not crypto:
        return dict(item, deferred="NYSE_CLOSED")
    side = "sell" if stop else "buy"
    identity = "|".join([BAR, sleeve, symbol, side, gate.digest(target.encode())])
    order = dict(client_order_id="bb-"+gate.digest(identity.encode())[:40], symbol=symbol,
                 side=side, type="market", time_in_force="gtc" if crypto else "day")
    if stop:
        order["qty"] = "0.001995000"
    else:
        order["notional"] = target
    return dict(item, order=order)


def expected_plan(snapshot, balances):
    stop = D(balances["virtual_equity"]) <= STOP
    symbols = (BTC, "GLD") if stop else ("GLD", BTC)
    intents = [intent(symbol, stop) for symbol in symbols]
    if stop:
        units = D(intents[0]["order"]["qty"])
        coin = snapshot["positions"][-1]
        gate.check(all(D(coin[k])-units == FLOOR for k in ("qty", "available")), "OWNER_FLOOR")
    return dict(schema="gelt.barbell.paper.plan.v1", origin=gate.ORIGIN, tier3_locked=True,
                bar_utc=BAR, at=snapshot["at"], breaker=stop,
                unspent_cash=balances["virtual_cash"] if stop else str(RESERVE),
                intents=intents, sleeve_budget=balances)


def packet(state, snapshot, budget):
    state.mkdir(mode=0o700)
    now = gate.timestamp(snapshot["at"])
    put(state/"paper.env", b"", now)
    manifest = dict(origin=gate.ORIGIN, OwnerBTCFloor=str(FLOOR),
                    route="ROUTE_SHADOW_ONLY", tier3_locked=True,
                    receipt_sha256=put(state/"receipt.json", receipt(), now),
                    snapshot_sha256=put(state/"snapshot.json", snapshot, now))
    if budget is not None:
        manifest["sleeve_budget_sha256"] = put(state/gate.BUDGET, budget, now)
    digest = put(state/"manifest.json", manifest, now)
    put(state/gate.MARKER, dict(packet="SUPERVISED_PAPER_SOAK_2", manifest_sha256=digest,
                               approved_at=BAR, expires_at="2025-07-03T00:00:00Z"), now)
    return digest


def journal(state, at, manifest, orders, latched):
    """Synthetic receipts only. No order transport or execution simulator."""
    now = gate.timestamp(at)
    folder = state/"journal"
    folder.mkdir(mode=0o700)
    hashes, fills = {}, []
    for order in orders:
        key, symbol = order["client_order_id"], order["symbol"]
        names = [key+".json"]
        if order["side"] == "buy":
            names.append("crypto-buy.json" if symbol == BTC else "etf-buy.json")
        for name in names:
            hashes[name] = put(folder/name, order, now)
        fills.append(dict(idempotency_key=key, symbol=symbol, side=order["side"], fill_bps="9",
                          abs_fill_bps="9", fee_bps="1", abs_fee_bps="1",
                          slippage_bps="10", abs_slippage_bps="10"))
    inventory = "".join(f"{name} {hashes[name]}\n" for name in sorted(hashes))
    drift = dict(fail_closed=False, threshold_bps="10", median_abs_drift_bps="10",
                 matched=len(fills), unmatched_shadow=0, fills=fills)
    meta = dict(heartbeat_utc=at, claims_utc=at, drift_utc=at,
                journal_sha256=gate.digest(inventory.encode()),
                drift_sha256=put(state/"drift.json", drift, now),
                manifest_sha256=manifest, breaker_latched=latched, tier3_locked=True)
    put(state/"journal.json", meta, now)


def gates(state, at, refusal=None, latch=False):
    args = ["--state-dir", str(state)]
    now = gate.timestamp(at)
    ready = gate.run([*args, "--dry-run=true", "--require-approval"], now=now)
    health = gate.run(args, healthcheck.audit, now)
    expected = {"ready": False, "reason": refusal} if refusal else {"ready": True}
    gate.check(ready == expected, "UNEXPECTED_PREFLIGHT")
    reason = "BREAKER" if latch else refusal
    expected = {"healthy": False, "reason": reason} if reason else {"healthy": True}
    gate.check(health == expected, "UNEXPECTED_HEALTH")
    return dict(preflight=refusal or "READY", health=reason or "HEALTHY")


@contextmanager
def executable(binary):
    # Pin one trusted executable across all three cases without reading its contents.
    if binary is None:
        yield None
        return
    fd = os.open(binary, os.O_PATH | os.O_NOFOLLOW)
    try:
        info = os.fstat(fd)
        gate.check(stat.S_ISREG(info.st_mode) and info.st_uid in (0, os.geteuid())
                   and info.st_mode & 0o100 and not info.st_mode & 0o6022, "UNSAFE_BINARY")
        yield fd
    finally:
        os.close(fd)


@contextmanager
def network_filter():
    """Export a native libseccomp filter for setpriv. Never relax on error."""
    # With no HOME, ctypes may ask the host name service for a user directory.
    no_home = "HOME" not in os.environ
    if no_home:
        os.environ["HOME"] = "/nonexistent"
    try:
        import ctypes
    finally:
        if no_home:
            del os.environ["HOME"]
    lib = ctypes.CDLL("libseccomp.so.2")
    lib.seccomp_init.restype = ctypes.c_void_p
    allow, kill = 0x7fff0000, 0x80000000  # SCMP_ACT_ALLOW, SCMP_ACT_KILL_PROCESS
    ctx = ctypes.c_void_p(lib.seccomp_init(allow))
    gate.check(ctx.value, "NO_SECCOMP")
    try:
        # No inherited sockets. Also block asynchronous socket creation.
        for name in (b"socket", b"socketpair", b"connect", b"io_uring_setup"):
            number = lib.seccomp_syscall_resolve_name(name)
            gate.check(number >= 0 and lib.seccomp_rule_add(
                ctx, ctypes.c_uint32(kill), number, 0) == 0, "NO_SECCOMP")
        with os.fdopen(os.memfd_create("rehearsal-filter"), "w+b") as rules:
            gate.check(lib.seccomp_export_bpf(ctx, rules.fileno()) == 0, "NO_SECCOMP")
            rules.seek(0)
            yield rules.fileno()
    finally:
        lib.seccomp_release(ctx)


def isolated_args(fd, rules, budget):
    # Landlock grants only runtime dependencies and read-only synthetic inputs.
    # No home, environment stub, output directory or host account is granted.
    binary = f"/proc/self/fd/{fd}"
    args = ["/usr/bin/setpriv", "--no-new-privs", "--seccomp-filter",
            f"/proc/self/fd/{rules}", "--landlock-access", "fs"]
    def grant(access, path):
        args.extend(["--landlock-rule", f"path-beneath:{access}:{path}"])

    grant("read-file,execute", binary)
    grant("read-file,execute", "/usr/bin/python3")
    for folder in ("/usr/lib", "/usr/lib64"):
        if os.path.isdir(folder):
            grant("read-dir,read-file,execute", folder)
    grant("read-file,read-dir", "/usr/share/zoneinfo")
    grant("read-dir", ".")
    grant("read-file", "receipt.json")
    grant("read-file", "snapshot.json")
    if budget:
        grant("read-file", gate.BUDGET)
    return [*args, "--", binary]


def planner(fd, state, expected):
    args = ["--dry-run=true", "--forward", "receipt.json", "--snapshot", "snapshot.json"]
    if expected is not None:
        args += ["--sleeve-budget", gate.BUDGET]
    with gate.root(str(state)) as root, network_filter() as rules:
        before = gate.inventory(root)
        command = isolated_args(fd, rules, expected is not None)
        result = subprocess.run([*command, *args], cwd=state, env={"GOMAXPROCS": "2"},
                                pass_fds=(fd, rules), stdin=subprocess.DEVNULL,
                                capture_output=True, timeout=10, check=False)
        gate.check(before == gate.inventory(root), "PLANNER_MODIFIED_FIXTURES")
    if expected is None:
        gate.check(result.returncode == 1 and not result.stdout and result.stderr ==
                   b"expected local JSON fixtures or --audit-paper-drift shadow.jsonl paper.jsonl\n",
                   "MISSING_BUDGET_ACCEPTED")
        return None
    gate.check(result.returncode == 0 and not result.stderr, "PLANNER_FAILED")
    plan = gate.decode(result.stdout)
    # Keep JSON booleans distinct from numbers and reject any extra intent.
    gate.check(encode(plan) == encode(expected), "PLAN_MISMATCH")
    return plan


def scenario(base, name, fd):
    loss = name == "loss"
    missing = name == "missing_budget"
    state = base/name
    snapshot, budget, balances = account(loss)
    at = snapshot["at"]
    manifest = packet(state, snapshot, None if missing else budget)
    plan = None if missing else expected_plan(snapshot, balances)
    if fd is not None:
        plan = planner(fd, state, plan)
    if missing:
        return dict(name=name, equity=snapshot["equity"], virtual_equity=None,
                    **gates(state, at, "SLEEVE_REQUIRED"))
    orders = [item["order"] for item in plan["intents"] if "order" in item]
    journal(state, at, manifest, orders, plan["breaker"])
    checks = gates(state, at, "BREAKER" if loss else None)
    row = dict(name=name, equity=snapshot["equity"], virtual_equity=balances["virtual_equity"],
               virtual_cash=balances["virtual_cash"], breaker=plan["breaker"],
               unspent_cash=plan["unspent_cash"], **checks)
    if loss:
        gate.check(D(row["equity"]) == D("99924.74") and D(row["virtual_equity"]) == D("424.99")
                   and D(row["virtual_equity"])-INITIAL == D("-75.01") and plan["breaker"],
                   "LOSS_MISMATCH")
        row.update(loss_usd="-75.01", deferred=plan["intents"][1]["deferred"],
                   btc_exit_qty=orders[0]["qty"])
        # Isolate the latch from the equity check. The same recovered packet
        # must pass without the latch and fail health with it.
        rebound, ledger, _ = account(True, True)
        for latched in (False, True):
            control = base/("latched" if latched else "control")
            sha = packet(control, rebound, ledger)
            journal(control, at, sha, orders, latched)
            gates(control, at, latch=latched)
        row["health_latch_on_recovery"] = "BREAKER"
    else:
        row.update(etf_usd=orders[0]["notional"], crypto_usd=orders[1]["notional"])
    return row


def rehearse(binary=None):
    with localcontext() as ctx, tempfile.TemporaryDirectory(prefix="gelt-rehearsal-", dir="/tmp") as tmp:
        ctx.prec = 50
        ctx.traps[Inexact] = True
        with executable(binary) as fd:
            rows = [scenario(Path(tmp), name, fd) for name in ("healthy", "loss", "missing_budget")]
    return dict(schema="gelt.paper.rehearsal.v1", synthetic=True, tier3_locked=True,
                OwnerBTCFloor=str(FLOOR), planner="external_dry_run" if binary else "python_only",
                scenarios=rows)


def publish(directory, summary):
    data = json.dumps(summary, sort_keys=True, separators=(",", ":")).encode()+b"\n"
    with gate.root(str(Path(directory).absolute())) as fd:
        try:
            gate.private(os.stat(SUMMARY, dir_fd=fd, follow_symlinks=False))
        except FileNotFoundError:
            pass
        tmp = ".rehearsal-"+os.urandom(12).hex()
        handle = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600, dir_fd=fd)
        try:
            with os.fdopen(handle, "wb") as stream:
                os.fchmod(handle, 0o600)
                stream.write(data)
                stream.flush()
                os.fsync(handle)
            os.replace(tmp, SUMMARY, src_dir_fd=fd, dst_dir_fd=fd)
            os.fsync(fd)
        finally:
            try:
                os.unlink(tmp, dir_fd=fd)
            except FileNotFoundError:
                pass


def markdown(summary):
    rows = [f"### Synthetic Paper rehearsal ({summary['planner']})", "",
            "| Scenario | Account USD | Sleeve USD | Preflight | Health |",
            "|---|---:|---:|---|---|"]
    for row in summary["scenarios"]:
        rows.append(f"| {row['name']} | {row['equity']} | {row['virtual_equity'] or 'n/a'} | "
                    f"{row['preflight']} | {row['health']} |")
    good, stop, _ = summary["scenarios"]
    rows.extend(["", f"ETF ${good['etf_usd']} · crypto ${good['crypto_usd']} · reserve ${good['unspent_cash']}",
                 "", f"GLD {stop['deferred']} · recovery latch {stop['health_latch_on_recovery']} · "
                 f"protected BTC {summary['OwnerBTCFloor']}"])
    return "\n".join(rows)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--bin", type=Path, help="trusted local gelt-barbell-paper executable")
    parser.add_argument("--output-dir", default=".", help="existing private 0700 directory")
    args = parser.parse_args(argv)
    try:
        report = rehearse(args.bin)
        publish(args.output_dir, report)
    except (gate.Refusal, OSError, ValueError, KeyError, TypeError, ArithmeticError,
            subprocess.SubprocessError) as exc:
        print(str(exc) if isinstance(exc, gate.Refusal) else "REHEARSAL_FAILED", file=sys.stderr)
        return 1
    print(markdown(report))
    return 0


if __name__ == "__main__":
    sys.exit(main())
