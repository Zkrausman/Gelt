"""Offline morning brief from private, frozen shadow publications."""

import argparse
from contextlib import ExitStack
from datetime import date, datetime, timedelta, timezone
from decimal import Decimal as D, Inexact, localcontext
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import stat
import sys

if __package__:
    from . import healthcheck as health
else:
    sys.dont_write_bytecode = True
    spec = importlib.util.spec_from_file_location("healthcheck", Path(__file__).with_name("healthcheck.py"))
    health = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(health)

audit = health.audit
FLOOR = D("0.000207247")
DAY = 86400
NS = 10**9
MODES = ("fixed", "invvol")
ERRORS = health.INPUT_ERRORS + (ArithmeticError, AttributeError, IndexError, RuntimeError)


class Hold(ValueError):
    pass


def require(ok, reason):
    if not ok:
        raise Hold(reason)


def safe(path):
    path = Path(path).absolute()
    for part in path.parts:
        name = part.lower()
        require(name not in ("..", ".git", ".gelt-brk150-paper") and ".env" not in name
                and "sealed-holdout" not in name and "gelt-datalake" not in name, "restricted_path")
    return path


def private(info, directory=False):
    mode = stat.S_IFDIR | 0o700 if directory else stat.S_IFREG | 0o600
    require(info.st_uid == os.geteuid() and info.st_mode == mode
            and (directory or info.st_nlink == 1), "unsafe_permissions_or_link")


def decode(raw):
    def invalid(_):
        raise Hold("invalid_number")
    def fields(pairs):
        row = health.unique(pairs)
        require(row.get("tier3_locked", True) is True, "tier3_unlocked")
        if "options_live_unlock_usd" in row:
            require(row["options_live_unlock_usd"] in ("2500.00", 2500), "options_lock")
        require(row.get("live_allocated", "0.00") == "0.00", "live_allocation")
        require(row.get("owner_btc_floor", FLOOR) == FLOOR and
                row.get("OwnerBTCFloor", str(FLOOR)) == str(FLOOR), "owner_btc_floor")
        return row
    def number(token):
        require(re.fullmatch(r"-?[0-9]{1,33}\.[0-9]{1,32}", token), "invalid_number")
        return D(token)
    return json.loads(raw.decode("utf-8"), object_pairs_hook=fields,
                      parse_float=number, parse_constant=invalid)


def canonical(obj):
    return json.dumps(obj, sort_keys=True, separators=(",", ":"), allow_nan=False).encode()


def seconds(dt):
    delta = dt - datetime(1970, 1, 1, tzinfo=timezone.utc)
    return delta.days * DAY + delta.seconds


class Evidence:
    """Check identities again after all gates, including across directories."""

    def __init__(self):
        self.seen = {}

    def remember(self, path, info):
        require(health.same_publication(self.seen.setdefault(path, info), info), "publication_changed")

    def directory(self, path):
        with health.publication_directory(safe(path)) as fd:
            info = os.fstat(fd)
            private(info, True)
            self.remember(path, info)
        return True

    def read(self, path, limit=512 << 10):
        self.directory(path.parent)
        with health.publication_directory(path.parent) as fd:
            info = os.stat(path.name, dir_fd=fd, follow_symlinks=False)
            private(info)
            require(0 < info.st_size <= limit, "invalid_size")
            self.remember(path, info)
            return health.bounded(Path(path.name), limit, dir_fd=fd, expected=info)

    def verify(self):
        for path, info in self.seen.items():
            if stat.S_ISDIR(info.st_mode):
                self.directory(path)
            else:
                with health.publication_directory(path.parent) as fd:
                    self.remember(path, os.stat(path.name, dir_fd=fd, follow_symlinks=False))


def daily(e, root, now):
    close = now.replace(hour=0, minute=0, second=0, microsecond=0)
    stamp = close.strftime("%Y-%m-%dT00:00:00Z")
    opened = (close-timedelta(days=1)).strftime("%Y-%m-%dT00:00:00Z")
    # Address the UTC generation directly. Never follow the service's current pointer.
    e.directory(root/"state")
    forward = root/"state"/"forward"
    e.directory(forward)
    with health.publication_directory(forward) as fd:
        try:
            os.stat("current", dir_fd=fd, follow_symlinks=False)
        except FileNotFoundError:
            pass
        else:
            raise Hold("unexpected_current_pointer")
    folder = forward/f"close-{seconds(close)}"
    data, snap, routes = (decode(e.read(folder/name, 16 << 20))
                          for name in ("fleet.export.json", "snapshot.json", "routes.json"))
    books = data["Fleet"]
    require(data["Schema"] == "gelt.synthetic.replay.v1" and data["Source"]["Mode"] == "replay"
            and isinstance(books, list) and 1 <= len(books) <= 16, "invalid_export")
    ids = {b["strategy_id"] for b in books}
    require(len(ids) == len(books) and all(re.fullmatch("[a-z][a-z0-9_-]{0,63}", k) for k in ids)
            and all(health.conserved(b) and b["mode"] == "replay" and b["Freshness"] == "current"
                    and b["bar_ts"] == opened and type(b["Bars"]) is int and b["Bars"] > 0
                    and health.amount(b, "Drawdown") >= 0
                    and all(re.fullmatch("(BTC|ETH|SOL|AVAX|LINK|LTC)/USD", leg["Symbol"])
                            and isinstance(leg["Regime"], str) for leg in b["Legs"]) for b in books),
            "stale_or_unconserved_books")
    require(snap["tier3_locked"] is True and routes["tier3_locked"] is True, "tier3_unlocked")
    require(snap["schema"] == "gelt.lifecycle.snapshot.v1" and snap["generated_at"] == stamp
            and snap["mode"] == "replay" and snap["allocations"] == {}
            and type(snap["cash_reserve"]) is int and snap["cash_reserve"] == 1
            and snap["stages"] == dict.fromkeys(ids, "shadow_active")
            and health.current_receipts(snap["recent_receipts"], ids, stamp), "invalid_shadow_cycle")
    require(routes["schema"] == "gelt.simulated.routes.v1" and set(routes) <= {
            "schema", "tier3_locked", "owner_btc_floor", "inventory", "sleeves", "close_sha256"}
            and routes["sleeves"].keys() == ids, "invalid_routes")
    free = routes["inventory"].copy()
    require(all(re.fullmatch("[A-Z][A-Z0-9]{0,15}", asset) and type(qty) in (int, D) and qty >= 0
                for asset, qty in free.items()), "invalid_inventory")
    require(routes["owner_btc_floor"] == FLOOR and free["BTC"] >= FLOOR, "owner_btc_floor")
    free["BTC"] -= FLOOR
    for sleeve in routes["sleeves"].values():
        require(set(sleeve) <= {"route", "action", "halt_new_entries", "weight", "positions",
                               "options", "zero_before", "receipt_key", "reason_code"}
                and sleeve["route"] == "ROUTE_SHADOW_ONLY" and sleeve["action"] == "HOLD"
                and sleeve["halt_new_entries"] is True and type(sleeve["weight"]) is int
                and sleeve["weight"] == 0, "unsafe_sleeve")
        if "options" in sleeve:
            require(sleeve["options"]["live_lock"] == "OPTIONS_BELOW_UNLOCK", "options_lock")
        for asset, qty in sleeve["positions"].items():
            require(type(qty) in (int, D) and 0 <= qty <= free[asset],
                    "owner_btc_floor" if asset == "BTC" else "invalid_position")
            free[asset] -= qty
    return dict(books=len(ids), tier3_locked=True, owner_btc_floor=str(FLOOR))


def transitions(book, start, end):
    state, last = "SHADOW", ""
    changes = {("SHADOW", "DEMOTED"): "DRAWDOWN_DECAY",
               ("DEMOTED", "COOLDOWN"): "PEAK_RECOVERED",
               ("COOLDOWN", "DEMOTED"): "COOLDOWN_RESET",
               ("COOLDOWN", "SHADOW"): "COOLDOWN_COMPLETE"}
    for row in book["transitions"]:
        day = row["date"]
        require(set(row) == {"date", "from", "to", "reason"} and date.fromisoformat(day).isoformat() == day
                and start[:10] <= day < end[:10] and day > last and row["from"] == state
                and changes[(state, row["to"])] == row["reason"], "invalid_transition")
        state, last = row["to"], day
    require(book["state"] == state, "invalid_lifecycle_state")


def barbell(e, root, now):
    raw = [e.read(root/"barbell-forward"/name) for name in health.BARBELL_NAMES + audit.CAPPED_NAMES]
    life = [e.read(root/"barbell-lifecycle"/name, 64 << 10)
            for name in ("barbell.lifecycle.json", audit.CAPPED_REPORT)]
    for item in raw + life:
        doc = decode(item)
        require(doc["tier3_locked"] is True, "tier3_unlocked")
        require(health.midnight(doc["as_of"]) == now.date(), "stale_or_future_forward")
    v1 = audit.verified_books(life[0], raw[:2], now, health.unique, health.barbell_document)
    capped = audit.verified_books(life[1], raw[2:], now, health.unique,
        lambda data, mode: audit.capped_receipt(data, mode, health.unique, v1[mode]))
    require(all(v1["fixed"][k] == v1["invvol"][k] for k in audit.HISTORY), "mixed_history")
    reports = [decode(item) for item in life]
    result = {}
    for i, mode in enumerate(MODES):
        a, b = v1[mode], capped[mode]
        require(a["state"] == b["state"] == "active", "inactive_forward")
        # capped_receipt checks the actual cap clamp. Reuse the v1 history,
        # holding, drawdown and breaker checks with its own strategy and cap pair.
        require(json.dumps(b, separators=(",", ":")).encode() == raw[2+i], "noncanonical_companion")
        normalized = dict(b, strategy=a["strategy"], etf_cap=a["etf_cap"], crypto_cap=a["crypto_cap"])
        health.barbell_document(json.dumps(normalized, separators=(",", ":")).encode(), mode)
        for report in reports:
            book = report["books"][i]
            require(set(report) == {"schema", "books", "tier3_locked", "route", "qualification",
                                    *audit.GENERATION} and set(book) == {"receipt_sha256", "mode", "state",
                                    "action", "transitions", "verified", "tier3_locked", "route", "qualification"},
                    "invalid_lifecycle")
            transitions(book, a["crypto_first_date"], a["as_of"])
        result[mode] = dict(v1_usd=a["equity"], capped_core_usd=b["equity"],
                            delta_usd=str(D(b["equity"])-D(a["equity"])),
                            etf_changed=a["etf_held"] != b["etf_held"],
                            crypto_changed=a["crypto_held"] != b["crypto_held"],
                            v1_lifecycle=reports[0]["books"][i]["state"],
                            lifecycle=reports[1]["books"][i]["state"], action=reports[1]["books"][i]["action"])
    return result


def options(e, root, now):
    folder = root/"options-audit"
    report, clock, ledger = [e.read(folder/name, limit) for _, name, limit in audit.PUBLICATIONS]
    info = e.seen[folder/"options.ledger.json"]
    last_write = info.st_mtime_ns
    require(all(e.seen[folder/name].st_mtime_ns <= last_write for _, name, _ in audit.PUBLICATIONS)
            and 0 <= seconds(now)*NS+now.microsecond*1000-last_write <= 5*DAY*NS, "stale_options_ledger")
    observed = audit.latest_sessions(clock)
    due = now.date()-timedelta(days=int((now.hour, now.minute) < (21, 15)))
    while not audit.session_day(due):
        due -= timedelta(days=1)
    require(len(observed) >= 2 and observed[-1][0][0].date() >= due and
            seconds(observed[-1][0][0])*NS+observed[-1][0][1] <= last_write, "stale_options_sessions")
    corpus, doc = decode(report), decode(ledger)
    for row in (corpus, doc):
        require(row["tier3_locked"] is True, "tier3_unlocked")
        require(row["options_live_unlock_usd"] == "2500.00" and row["route"] == "ROUTE_SHADOW_ONLY"
                and row["feed"] == "indicative", "options_lock")
    require(doc["live_allocated"] == "0.00" and doc["unresolved_quote_holds"] == 0
            and doc["reconciliation_status"] == "RECONCILED", "options_unreconciled")
    require(set(corpus) == {"tier3_locked", "route", "options_live_unlock_usd", "feed", "disclaimer",
                            "qualification", "close_dte", "contract_terms_status", "roots", "aggregate"}
            and corpus["qualification"] == "NOT_QUALIFIED" and type(corpus["close_dte"]) is int and corpus["close_dte"] == 2
            and corpus["disclaimer"] == "Indicative != OPRA" and corpus["roots"].keys() == audit.ROOTS
            and corpus["contract_terms_status"] in ("VERIFIED_STANDARD_CONTRACTS", "UNVERIFIED_CONTRACT_TERMS"),
            "invalid_options_audit")
    tape = "".join(f"{digest}.json={at}\n" for _, digest, at in observed)
    # The sibling validator handles exact recurring ratios on ledger wires.
    exact = audit.document(ledger)
    require(ledger.endswith(b"\n") and audit.ledger_header(exact, observed, hashlib.sha256(tape.encode()).hexdigest()),
            "invalid_options_header")
    captures = root/"options-snapshots"
    e.directory(captures)
    remaining = 128 << 20
    counts = {k: [0, 0] for k in audit.ROOTS}
    with health.publication_directory(captures) as fd:
        names = set()
        for line in clock.decode("ascii").splitlines():
            name, at = line.split("=")
            require(re.fullmatch(r"[a-f0-9]{64}\.json", name), "invalid_capture_name")
            names.add(name)
            raw = e.read(captures/name, min(remaining, 8 << 20))
            remaining -= len(raw)
            snap = decode(raw)
            require(list(snap) == ["utc_date", "feed", "quotes"] and 2 <= len(snap["quotes"]) <= 15064
                    and hashlib.sha256(raw).hexdigest()+".json" == name and snap["feed"] == "indicative"
                    and snap["utc_date"] == at[:10] and isinstance(snap["quotes"], list)
                    and json.dumps(snap, separators=(",", ":")).encode() == raw, "invalid_capture")
            roots, prior = set(), ""
            for quote in snap["quotes"]:
                symbol = quote["symbol"]
                match = re.fullmatch(r"(SPY|IBIT|QQQ)([0-9]{6})[CP][0-9]{8}", symbol)
                require(match and int(symbol[-8:]) > 0 and symbol > prior
                        and list(quote) == ["symbol", "bid", "ask", "timestamp"]
                        and 1 <= (date.fromisoformat("20"+match[2])-date.fromisoformat(at[:10])).days <= 45,
                        "invalid_quote")
                instant, nanos = audit.stamp(at)
                when, fraction = audit.stamp(quote["timestamp"])
                age = (seconds(instant)-seconds(when))*NS + nanos-fraction
                require(when.date() == instant.date() and 0 <= age <= 900*NS, "stale_quote")
                require(all(re.fullmatch(r"[0-9]{1,16}(?:[.][0-9]{1,16})?", quote[k]) for k in ("bid", "ask"))
                        and 0 < D(quote["bid"]) <= D(quote["ask"]), "invalid_market")
                counts[match[1]][1] += 1
                roots.add(match[1])
                prior = symbol
            for symbol in roots:
                counts[symbol][0] += 1
        listing = os.open(".", os.O_RDONLY | os.O_DIRECTORY, dir_fd=fd)
        try:
            with os.scandir(listing) as entries:
                for entry in entries:
                    require(entry.name in names, "unmapped_capture")
        finally:
            os.close(listing)
        require(audit.reconcile(exact, observed, fd, None), "options_reconciliation")
    counts["aggregate"] = [len(names), sum(v[1] for v in counts.values())]
    metrics = ("median_spread_drag_bps", "p90_spread_drag_bps")
    candidates = ("credit_candidates", "debit_candidates", "eligible_credit_pairs", "eligible_debit_pairs")
    counters = ("captures", "quotes", "unverified_contract_quotes", "rejected_zero",
                "rejected_crossed", "rejected_stale", *candidates)
    for symbol, (captures_seen, quotes) in counts.items():
        stats = corpus["aggregate"] if symbol == "aggregate" else corpus["roots"][symbol]
        require(set(stats) == {*counters, *metrics}
                and all(type(stats[k]) is int and stats[k] >= 0 for k in counters)
                and stats["captures"] == captures_seen and stats["quotes"] == quotes
                and stats["rejected_zero"] == stats["rejected_crossed"] == stats["rejected_stale"] == 0
                and stats["unverified_contract_quotes"] <= quotes, "options_audit_counts")
        if quotes:
            median, p90 = (health.bench_metric(str(stats[k])) for k in metrics)
            require(0 <= median <= p90 < 10000, "options_spreads")
        else:
            require(all(stats[k] is None for k in metrics), "options_spreads")
        for side in ("credit", "debit"):
            require(stats[f"eligible_{side}_pairs"] <= stats[f"{side}_candidates"] <= quotes*(quotes-1)//2,
                    "options_candidates")
    require(all(corpus["aggregate"][k] == sum(r[k] for r in corpus["roots"].values())
                for k in candidates), "options_totals")
    unverified = corpus["aggregate"]["unverified_contract_quotes"]
    require(unverified == sum(r["unverified_contract_quotes"] for r in corpus["roots"].values())
            and bool(unverified) == (corpus["contract_terms_status"] == "UNVERIFIED_CONTRACT_TERMS"),
            "options_contract_terms")
    require(not unverified, "unverified_contract_terms")
    return dict(options_live_unlock_usd=doc["options_live_unlock_usd"], live_allocated=doc["live_allocated"],
                reconciliation=doc["reconciliation_status"], open_count=doc["open_count"],
                closed_count=doc["closed_count"], equity_usd=str(doc["equity_usd"]),
                last_session=observed[-1][2][:10], terms=corpus["contract_terms_status"])


def rehearsal(e, path):
    path = safe(path)
    require(path.name == "rehearsal-summary.json", "invalid_rehearsal_name")
    doc = decode(e.read(path, 32 << 10))
    # FLEET-829 is a fixed synthetic exercise, never evidence of a real soak.
    require(doc["planner"] in ("python_only", "external_dry_run"), "invalid_rehearsal_mode")
    expected = dict(schema="gelt.paper.rehearsal.v1", synthetic=True, tier3_locked=True,
                    OwnerBTCFloor=str(FLOOR), planner=doc["planner"], scenarios=[
        dict(name="healthy", equity="99999.75", virtual_equity="500.00", virtual_cash="500.00",
             breaker=False, unspent_cash="50.00", preflight="READY", health="HEALTHY",
             etf_usd="225.00", crypto_usd="225.00"),
        dict(name="loss", equity="99924.74", virtual_equity="424.99", virtual_cash="100.00",
             breaker=True, unspent_cash="100.00", preflight="BREAKER", health="BREAKER",
             loss_usd="-75.01", deferred="NYSE_CLOSED", btc_exit_qty="0.001995000",
             health_latch_on_recovery="BREAKER"),
        dict(name="missing_budget", equity="99999.75", virtual_equity=None,
             preflight="SLEEVE_REQUIRED", health="SLEEVE_REQUIRED")])
    require(canonical(doc) == canonical(expected), "rehearsal_contract")
    return dict(status="synthetic", planner=doc["planner"])


def evaluate(root, summary=None, now=None):
    now = now or datetime.now(timezone.utc)
    e = Evidence()
    checks, reasons = {}, []
    result = dict(schema="gelt.stage2.readiness.v1", as_of=now.date().isoformat(),
                  checks=checks, reasons=reasons, activation=False,
                  rehearsal=dict(status="not_supplied" if summary is None else "invalid"))

    def assess(label, read):
        try:
            value = read()
            checks[label] = True
            return value
        except ERRORS as exc:
            checks[label] = False
            reason = str(exc) if isinstance(exc, Hold) else "missing_or_invalid"
            reasons.append(label + "." + reason)
            return None

    with localcontext() as ctx:
        ctx.prec = 50
        ctx.traps[Inexact] = True
        if assess("private_root", lambda: e.directory(root)):
            for label, reader in (("shadow", daily), ("barbell", barbell), ("options", options)):
                result[label] = assess(label, lambda: reader(e, root, now))
            if result["barbell"]:
                for mode, row in result["barbell"].items():
                    if row["lifecycle"] != "SHADOW" or row["v1_lifecycle"] != "SHADOW":
                        checks["barbell"] = False
                        reasons.append("barbell."+mode+".lifecycle_not_shadow")
        if summary is not None:
            result["rehearsal"] = assess("rehearsal", lambda: rehearsal(e, summary)) or result["rehearsal"]
        assess("stable_publications", e.verify)
    result["healthcheck"] = {k: bool(checks.get(k)) for k in ("shadow", "barbell")}
    result["options_audit_health"] = bool(checks.get("options"))
    result["verdict"] = "READINESS_HOLD" if reasons else "READINESS_PASS"
    return result


def markdown(report):
    rows = [f"# Stage 2 · {report['as_of']} UTC · {report['verdict']}", "",
            "Offline evidence only. No activation or trading authority.", "",
            " | ".join(f"{k} {'OK' if v else 'HOLD'}" for k, v in report["checks"].items())]
    if report["reasons"]:
        rows.extend(["", "Failed gates — " + ", ".join(report["reasons"])])
    if report.get("shadow"):
        rows.append(f"\nTier 3 locked · protected BTC {report['shadow']['owner_btc_floor']}")
    if report.get("barbell"):
        rows += ["", "| Mode | v1 USD | Capped USD | Δ USD | Capped lifecycle |",
                 "|---|---:|---:|---:|---|"]
        for mode in MODES:
            b = report["barbell"][mode]
            rows.append(f"| {mode} | {b['v1_usd']} | {b['capped_core_usd']} | {b['delta_usd']} | "
                        f"{b['lifecycle']} / {b['action']} |")
    if report.get("options"):
        o = report["options"]
        rows.append(f"\nIndicative options · {o['reconciliation']} · {o['last_session']} · "
                    f"{o['open_count']} open · {o['closed_count']} closed · "
                    f"live lock ${o['options_live_unlock_usd']} · allocated ${o['live_allocated']}")
    r = report["rehearsal"]
    rows.append(f"\nRehearsal · {r['status']} {r.get('planner', '')}".rstrip())
    return ("\n".join(rows)+"\n").encode()


def publish(files, root, summary, *, allow_missing_root):
    pending = []
    if files:
        try:
            with health.publication_directory(safe(root)) as fd:
                private(os.fstat(fd), True)
        except FileNotFoundError:
            require(allow_missing_root, "publication_changed")
    with ExitStack() as stack:
        for path, data in files:
            path = safe(path)
            require(path != root and root not in path.parents and path != summary
                    and path.name != "rehearsal-summary.json", "output_alias")
            parent = stack.enter_context(health.publication_directory(path.parent))
            private(os.fstat(parent), True)
            fd = os.open(".", os.O_RDONLY | os.O_DIRECTORY, dir_fd=parent)
            stack.callback(os.close, fd)
            for prior, _, name in pending:
                require(name != path.name or not os.path.samestat(os.fstat(fd), os.fstat(prior)), "output_alias")
            try:
                private(os.stat(path.name, dir_fd=fd, follow_symlinks=False))
            except FileNotFoundError:
                pass
            tmp = ".brief-"+os.urandom(12).hex()
            handle = os.open(tmp, os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW | os.O_WRONLY, 0o600, dir_fd=fd)
            pending.append((fd, tmp, path.name))
            stack.callback(discard, fd, tmp)
            with os.fdopen(handle, "wb") as f:
                os.fchmod(handle, 0o600)
                f.write(data)
                f.flush()
                os.fsync(handle)
        for fd, tmp, name in pending:
            os.replace(tmp, name, src_dir_fd=fd, dst_dir_fd=fd)
            os.fsync(fd)


def discard(fd, name):
    try:
        os.unlink(name, dir_fd=fd)
    except FileNotFoundError:
        pass


def main(argv=None, *, now=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--shadow-root", type=Path, required=True)
    parser.add_argument("--rehearsal", type=Path)
    parser.add_argument("--out-json", type=Path)
    parser.add_argument("--out-md", type=Path)
    args = parser.parse_args(argv)
    root = args.shadow_root.absolute()
    summary = args.rehearsal.absolute() if args.rehearsal else None
    result = evaluate(root, summary, now)
    raw = canonical(result)+b"\n"
    try:
        publish([(path, data) for path, data in ((args.out_json, raw), (args.out_md, markdown(result)))
                 if path], root, summary, allow_missing_root=not result["checks"]["private_root"])
    except ERRORS:
        print("READINESS_HOLD unsafe_or_unwritable_output", file=sys.stderr)
        return 1
    sys.stdout.write(raw.decode())
    return int(result["verdict"] != "READINESS_PASS")


if __name__ == "__main__":
    sys.exit(main())
