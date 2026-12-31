"""Run two synthetic five-session chains against trusted local Linux builds."""
from contextlib import ExitStack
from datetime import date, timedelta
from decimal import Decimal as D, Inexact, localcontext
import os
from pathlib import Path
import shutil
import stat
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
sys.dont_write_bytecode = True
sys.path[:0] = [str(HERE), str(HERE.parents[1])]
import decision_packet2 as packet
import preflight as gate
import rehearse_100k as demo
import stage2_gate as verifier
from ops.fleet import test_stage2_readiness as synthetic
from preflight import check, decode, digest
from rehearse_100k import encode, put

DAYS = ("2025-06-26", "2025-06-27", "2025-06-30", "2025-07-01", "2025-07-02")
FLOOR = "0.000207247"
BTC_MARK = D(100000)
PRICE = D(150)
OUTSIDE = D(99500) - D(FLOOR)*BTC_MARK
BUDGET = gate.BUDGET
LATCH = "breaker-latch.json"
HISTORY = "publications.json"
NOW = int(synthetic.NOW.timestamp())
morning = verifier.morning


def directory(path):
    path.mkdir(mode=0o700)
    gate.private(path.lstat(), True)
    return path


def read(path):
    with gate.root(str(path.parent)) as fd:
        return gate.read(fd, path.name)


def inventory(journal):
    return {p.name: read(p) for p in journal.iterdir()}


def replace_file(path, raw):
    tmp = path.parent / f".tmp-{path.name}"
    if tmp.exists():
        read(tmp)
        tmp.unlink()
    put(tmp, raw, NOW)
    os.replace(tmp, path)


def invoke(fd, cwd, *args, crash=False):
    # Only fixed flags, empty stdin and generated fixtures. Deny networking
    # even if a future binary accidentally changes its offline defaults.
    # Some compiled readers only check type and size. Require private,
    # single-link inputs on both sides of each read-only file handoff.
    inputs = {p: read(p) for p in args if isinstance(p, Path) and p.suffix in (".json", ".jsonl")}
    binary = f"/proc/self/fd/{fd}"
    if crash:
        check(len(args) == 2 and args[0] == "-reconcile-fills" and isinstance(args[1], Path), "CRASH")
        journal = args[1]
        staged = directory(cwd / ".torn-stage")
        try:
            for name, raw in inventory(journal).items():
                put(staged / name, raw, NOW)
            with demo.network_filter() as rules:
                cmd = ["/usr/bin/setpriv", "--no-new-privs", "--seccomp-filter", f"/proc/self/fd/{rules}",
                       "--landlock-access", "fs", "--landlock-rule", "path-beneath:read-dir:/",
                       "--landlock-rule", "path-beneath:read-file:/usr/share/zoneinfo",
                       "--landlock-rule", "path-beneath:read-file,execute:/usr/lib",
                       "--landlock-rule", f"path-beneath:execute,read-file:{binary}",
                       "--landlock-rule", f"path-beneath:read-file,write-file,make-reg,remove-file,refer:{cwd}",
                       "--", binary, args[0], staged]
                result = subprocess.run(cmd, cwd=cwd, env={"GOMAXPROCS": "1"}, pass_fds=(fd, rules),
                                        stdin=subprocess.DEVNULL, capture_output=True, timeout=15)
            check(all(read(path) == raw for path, raw in inputs.items()), "CHANGED_INPUT")
            check(result.returncode == 0 and not result.stderr and result.stdout, "CRASH")
            # Materialize the exact pre-rename torn state deterministically:
            # durable intent history + synced .budget-* temp, while keeping
            # sleeve-budget.json and all other journal files pre-rename.
            replace_file(journal / HISTORY, read(staged / HISTORY))
            put(journal / ".budget-torn", read(staged / BUDGET), NOW)
            return result
        finally:
            shutil.rmtree(staged, ignore_errors=True)
    with demo.network_filter() as rules:
        cmd = ["/usr/bin/setpriv", "--no-new-privs", "--seccomp-filter", f"/proc/self/fd/{rules}",
               "--landlock-access", "fs", "--landlock-rule", "path-beneath:read-dir:/",
               "--landlock-rule", "path-beneath:read-file:/usr/share/zoneinfo",
               "--landlock-rule", "path-beneath:read-file,execute:/usr/lib",
               "--landlock-rule", f"path-beneath:execute,read-file:{binary}",
               "--landlock-rule", f"path-beneath:read-file,write-file,make-reg,remove-file,refer:{cwd}",
               "--", binary, *args]
        result = subprocess.run(cmd, cwd=cwd, env={"GOMAXPROCS": "1"}, pass_fds=(fd, rules),
                                stdin=subprocess.DEVNULL, capture_output=True, timeout=15)
    check(all(read(path) == raw for path, raw in inputs.items()), "CHANGED_INPUT")
    if args[0] != "-paper-soak-kpi":
        check(result.returncode == 0 and not result.stderr, "COMPILED_GATE")
    return result


def balances(units, mark):
    # Every fill is at $150 with zero ETF fees. Re-mark only open inventory.
    basis, market = units*PRICE, units*mark
    cash = 500-basis
    return dict(initial_usd="500.00", realized_pnl_usd="0.00", fees_paid_usd="0.00",
                cost_basis_usd=demo.cents(basis), market_value_usd=demo.cents(market),
                virtual_cash=demo.cents(cash), virtual_equity=demo.cents(cash+market))


def ledger(units, published=True):
    lots = []
    if units:
        lots.append(dict(symbol="GLD", qty=str(units.normalize()), cost_basis_usd=demo.cents(units*PRICE)))
    seed = dict(initial_usd="500.00", realized_pnl_usd="0.00", fees_paid_usd="0.00", positions=lots)
    if published:
        seed.update(virtual_cash=demo.cents(500-units*PRICE), virtual_equity="500.00")
    return seed


def snapshot(at, units, mark):
    rows = [demo.position("BTC/USD", D(FLOOR), BTC_MARK)]
    if units:
        rows.append(demo.position("GLD", units, mark))
    return dict(at=at, equity=demo.cents(100000+units*(mark-PRICE)),
                free_cash=str(OUTSIDE+500-units*PRICE), positions=rows)


def conserve(book, units, mark):
    coin = book["positions"][0]
    check(coin["symbol"] == "BTC/USD" and coin["qty"] == coin["available"] == FLOOR
          and D(coin["price"]) == BTC_MARK, "OWNER_FLOOR")
    check(book["positions"][1:] == ([demo.position("GLD", units, mark)] if units else []), "UNITS")
    cash = D(book["free_cash"])
    drift = abs(cash+units*mark+D(FLOOR)*BTC_MARK-D(book["equity"]))
    check(cash-OUTSIDE == 500-units*PRICE >= 50 and drift == 0, "BALANCE")
    return drift


def forward(day, cap):
    first = date(2025, 3, 3)
    n = (date.fromisoformat(day)-first).days
    start = first.isoformat()+"T00:00:00Z"
    return dict(demo.receipt(), as_of=day+"T00:00:00Z", etf_cap=demo.cents(D(cap)), crypto_held="",
                bars_processed=n, crypto_first_date=start, etf_first_date=start,
                etf_bars_processed=sum(packet.stage.audit.session_day(first+timedelta(i)) for i in range(n)))


def session_decode(raw):
    # Keep invocation, I/O and field checks outside the decoder's exception boundary.
    try:
        return decode(raw)
    except ValueError:
        raise gate.Refusal("SESSION_DECODE") from None


def stage(folder, receipt, opening, source, units, mark, first):
    # The Go publisher's summary belongs to the last close. Validate it
    # there, then project only the accounting inputs for Python's seed reader.
    raw = read(source)
    check(raw == encode(ledger(units, not first)), "PUBLISHED_BUDGET")
    # Freeze the actual opening publisher bytes before the first mock fill or replay.
    put(folder/"publisher.json", raw, NOW)
    seed = session_decode(raw)
    if not first:
        del seed["virtual_cash"], seed["virtual_equity"]
        for lot in seed["positions"]:
            if "." not in lot["qty"]:
                lot["qty"] += ".0"  # Python requires a decimal point.
    state = directory(folder/"state")
    at = gate.timestamp(opening["at"])
    put(state/"paper.env", b"", at)
    manifest = dict(origin=gate.ORIGIN, OwnerBTCFloor=FLOOR, route="ROUTE_SHADOW_ONLY", tier3_locked=True,
                    receipt_sha256=put(state/"receipt.json", receipt, at),
                    snapshot_sha256=put(state/"snapshot.json", opening, at),
                    sleeve_budget_sha256=put(state/BUDGET, seed, at))
    pin = put(state/"manifest.json", manifest, at)
    put(state/gate.MARKER, dict(packet="SUPERVISED_PAPER_SOAK_2", manifest_sha256=pin,
        approved_at=receipt["as_of"], expires_at=receipt["as_of"][:10]+"T23:59:59Z"), at)
    projection = dict(publisher_sha256=digest(raw), manifest_sha256=pin,
                      seed_sha256=manifest["sleeve_budget_sha256"], current=balances(units, mark))
    put(folder/"projection.json", projection, at)
    args = ["--state-dir", str(state), "--dry-run=true", "--require-approval"]
    expected = {"ready": False, "reason": "BREAKER"} if mark == 100 else {"ready": True}
    check(gate.run(args, now=at) == expected, "PREFLIGHT")
    return state, pin, projection


def order_for(receipt, units, stop, deferred):
    target = "0.00" if stop else receipt["etf_cap"]
    delta = D(target)-units*PRICE
    side = "buy" if delta > 0 else "sell"
    identity = "|".join([receipt["as_of"], "etf", "GLD", side, digest(target.encode())])
    key = "bb-"+digest(identity.encode())[:40]
    intent = dict(sleeve="etf", symbol="GLD", target_usd=target, priority_flatten=stop)
    if deferred:
        return dict(intent, deferred="NYSE_CLOSED")
    order = dict(client_order_id=key, symbol="GLD", side=side, type="market", time_in_force="day")
    if side == "buy":
        order["notional"] = demo.cents(delta)
    else:
        order["qty"] = f"{-delta/PRICE:.9f}"
    return dict(intent, order=order)


def replies(order, day, qty, partial):
    key = order["client_order_id"]
    url = gate.ORIGIN+"/v2/orders"
    lookup = url+":by_client_order_id?client_order_id="+key
    ack = dict(client_order_id=key, symbol="GLD", side=order["side"],
               status="partially_filled" if partial else "filled")
    start = [dict(url=lookup, status=404, body=dict(code=40410000, message="order not found")),
             dict(url=url, status=200, body=ack)]
    end = dict(ack, id=f"11111111-2222-3333-4444-{day:012d}", filled_qty=str(qty),
               filled_avg_price=str(PRICE), fee_bps="0")
    if partial:
        end["closed"] = True
    return start, [dict(url=lookup, status=200, body=end)]


def claims(journal, order):
    key = order["client_order_id"]
    names = [key+".json"] + (["etf-buy.json"] if order["side"] == "buy" else [])
    result = {name: read(journal/name) for name in names}
    check(all(raw == encode(order) for raw in result.values()), "CLAIM")
    return result


def crash_before_rename(paper, root, journal, expected):
    before = inventory(journal)
    old = session_decode(before.pop(HISTORY))["Entries"]
    invoke(paper, root, "-reconcile-fills", journal, crash=True)
    after = inventory(journal)
    history = session_decode(after.pop(HISTORY))
    entries = history["Entries"]
    check(entries[:-1] == old and history["Digest"] == digest(encode(entries))
          and entries[-1]["Summary"] == expected, "INTENT")
    temps = [k for k in after if k.startswith(".budget-")]
    check(temps, "CRASH_TEMP_NONE")
    check(len(temps) == 1, "CRASH_TEMP_MULTI")
    pending = after.pop(temps[0])
    check(before == after and "etf-buy.json" in after, "TORN_COMMIT")
    return pending, history


def replay(paper, root, journal):
    return invoke(paper, root, "-reconcile-fills", journal).stdout


def publish(paper, root, journal, closing, terminal, units, stop, partial):
    for name, doc in (("post.json", closing), ("terminal.json", terminal)):
        path = journal/name
        if path.exists():
            read(path)
            path.unlink()
        put(path, doc, NOW)
    expected = dict(at=closing["at"], orders=1, fills=1, breaker=stop,
                    tier3_locked=True, **balances(units, PRICE))
    if partial:
        pending, intent = crash_before_rename(paper, root, journal, expected)
        check(pending == encode(ledger(units)) and read(journal/BUDGET) != pending, "CRASH")
    raw = replay(paper, root, journal)
    check(encode(session_decode(raw)) == encode(expected), "PUBLICATION")
    committed = inventory(journal)
    check(committed["post.json"] == encode(closing) and committed["terminal.json"] == encode(terminal),
          "SETTLEMENT_INPUTS")
    check(committed[BUDGET] == encode(ledger(units)) and
          session_decode(committed["cycle.json"])["cycle"]["confirmed_at"] == closing["at"] and
          not any(k.endswith("-buy.json") for k in committed), "RELEASE")
    if partial:
        check(session_decode(committed[HISTORY]) == intent and committed[BUDGET] == pending, "RECOVERY")
    check(replay(paper, root, journal) == raw and inventory(journal) == committed, "REPLAY")


def health(paper, root, state, pin, at, held, shadow, fill, stop):
    # Audit just this order against its independently frozen shadow quote.
    # Health accepts the per-ID drift schema without strategy or bar fields.
    folder = state.parent
    now = gate.timestamp(at)
    hashes = {}
    copies = directory(state/"journal")
    for name, raw in held.items():
        hashes[name] = put(copies/name, raw, now)
    for name, raw in (("shadow", shadow), ("paper", fill)):
        put(folder/(name+".jsonl"), raw, now)
    report = session_decode(invoke(paper, root, "--audit-paper-drift", folder/"shadow.jsonl",
                                   folder/"paper.jsonl").stdout)
    try:
        row, = report["fills"]
    except ValueError:
        raise gate.Refusal("DRIFT_FILL_COUNT") from None
    check(row.pop("strategy_id") == gate.CAPPED and row.pop("bar_utc") == at[:10]+"T00:00:00Z", "DRIFT_ID")
    text = "".join(f"{name} {hashes[name]}\n" for name in sorted(hashes))
    meta = dict(heartbeat_utc=at, claims_utc=at, drift_utc=at, journal_sha256=digest(text.encode()),
                drift_sha256=put(state/"drift.json", report, now), manifest_sha256=pin,
                breaker_latched=stop, tier3_locked=True)
    put(state/"journal.json", meta, now)
    return demo.gates(state, at, latch=stop)


def shadow_fill(receipt, order):
    return encode(dict(idempotency_key=order["client_order_id"], strategy_id=gate.CAPPED,
                       symbol="GLD", bar_utc=receipt["as_of"], side=order["side"],
                       fill_price="149.85", fee_bps="0", decision_price="150"))+b"\n"


def latch(journal, stop):
    if not stop:
        check(LATCH not in inventory(journal), "EARLY_LATCH")
        return False
    trigger = dict(schema="gelt.barbell.paper.breaker-latch.v1", latched_at_utc=DAYS[3]+"T21:00:00Z",
                   reason="account_equity", trigger_equity="425.00",
                   receipt_bar_utc=DAYS[3]+"T00:00:00Z", receipt_state="active")
    check(read(journal/LATCH) == encode(dict(trigger=trigger, sha256=digest(encode(trigger)))), "LATCH")
    return True


def sessions(root, paper, adverse):
    journal = directory(root/"publisher")
    units = D(0)
    put(journal/BUDGET, ledger(units, False), NOW)
    targets = [150, 225, 225, 225, 225] if adverse else [150, 225, 150, 225, 150]
    positions = ("1", "1.25", "1.5", "1.5", "0") if adverse else ("1", "1.5", "1", "1.5", "1")
    bars, rows, ids, samples, outcomes = [], [], set(), [], []
    shadows = fills = b""
    for i, day in enumerate(DAYS):
        folder = directory(root/day)
        partial, closed, stop = adverse and i == 1, adverse and i == 3, adverse and i >= 3
        at = day+("T21:00:00Z" if closed else "T13:30:00Z")
        mark = D(100) if closed else PRICE
        after = D(positions[i])
        receipt = forward(day, targets[i])
        opening = snapshot(at, units, mark)
        drift = conserve(opening, units, mark)
        state, pin, projection = stage(folder, receipt, opening, journal/BUDGET, units, mark, i == 0)
        intent = order_for(receipt, units, stop, closed)
        order = intent.get("order")
        qty = abs(after-units)
        start, terminal = replies(order, i+1, qty, partial) if order else ([], [])
        put(folder/"start.json", start, NOW)
        args = ("--forward", state/"receipt.json", "--snapshot", state/"snapshot.json",
                "--sleeve-budget", journal/BUDGET, "--dry-run=false", "--mock-journal", journal,
                "--mock-replies", folder/"start.json")
        result = session_decode(invoke(paper, root, *args).stdout)
        plan = result["plan"]
        check(plan["origin"] == gate.ORIGIN and plan["tier3_locked"] is True and plan["at"] == at
              and plan["bar_utc"] == receipt["as_of"] and plan["breaker"] is stop
              and plan["sleeve_budget"] == balances(units, mark)
              and encode(plan["intents"]) == encode([intent]), "PLAN")
        latched = latch(journal, stop)
        bars.append(dict(ts_utc=at, etf=dict(mid_usd=str(mark), spread_bps="0",
            size="0.25" if partial else "2", target_usd=str(targets[i]), fee_bps="0"),
            crypto=dict(mid_usd=str(BTC_MARK), spread_bps="0", size="1", target_usd="0", fee_bps="0")))
        if closed:
            check(result["mock_results"] == {} and units == after and
                  plan["sleeve_budget"]["virtual_equity"] == "425.00", "OFF_HOURS")
            checks = demo.gates(state, at, "BREAKER")
        else:
            key = order["client_order_id"]
            check(key not in ids and result["mock_results"] == {key: "submitted"}, "DUPLICATE")
            ids.add(key)
            held = claims(journal, order)
            shadow = shadow_fill(receipt, order)
            end = at.replace("13:30", "13:31")
            closing = snapshot(end, after, mark)
            drift += conserve(closing, after, mark)
            check(D(opening["free_cash"])-D(closing["free_cash"]) == (after-units)*PRICE, "CASH")
            publish(paper, root, journal, closing, terminal, after, latched, partial)
            fill = encode(dict(idempotency_key=key, strategy_id=gate.CAPPED, symbol="GLD",
                bar_utc=receipt["as_of"], side=order["side"], fill_price=str(PRICE), fee_bps="0"))+b"\n"
            fills += fill
            shadows += shadow
            samples.append(dict(bar_utc=end, qty=FLOOR, available=FLOOR))
            outcomes.append(dict(idempotency_key=key, status="partial_fill" if partial else "filled",
                                 filled_qty=str(qty)))
            published = read(journal/"paper.jsonl")
            check(published == fills, "FILL_LOG")
            checks = health(paper, root, state, pin, end, held, shadow, published.splitlines(True)[-1], latched)
        units = after
        files = inventory(journal)
        check({k[:-5] for k in files if k.startswith("bb-")} == ids and not any(
            k.endswith("-buy.json") for k in files), "ORDER_MARKERS")
        check(files["paper.jsonl"] == fills and files["evidence.json"] == encode(dict(tier3_locked=True,
            btc_balance_history=samples, order_outcomes=outcomes)), "EVIDENCE")
        check(read(folder/"projection.json") == encode(projection)
              and digest(read(state/BUDGET)) == projection["seed_sha256"], "PROJECTION")
        rows.append(dict(at=at, units=str(units), equity=balances(units, mark)["virtual_equity"],
                         breaker=latch(journal, stop), crash_replayed=partial, intent=plan["intents"][0],
                         accounting_drift_usd=demo.cents(drift), projection=projection, **checks))
    check(len(ids) == (4 if adverse else 5) and (not adverse or units == 0), "SEQUENCE")
    put(root/"shadow.jsonl", shadows, NOW)
    put(root/"tape.json", dict(schema="gelt.synthetic.barbell_drag.v1", tier3_locked=True,
        collar_bps="10", bars=bars), NOW)
    return rows, len(ids), files, shadows


def check_kpi(result, adverse, count):
    # The adverse fixture requires exit 1 *and* a complete, specific FAIL report.
    # Classify the process outcome before decoding, without copying child data.
    check(result.returncode == int(adverse), "KPI_EXIT" if result.stdout else "KPI_EXIT_EMPTY")
    check(result.stdout, "KPI_EMPTY")
    diagnostic = b"paper soak: partial_or_rejected\n" if adverse else b""
    check(result.stderr == diagnostic, "KPI_STDERR")
    try:
        kpi = decode(result.stdout)
    except (gate.Refusal, ValueError, RecursionError):
        raise gate.Refusal("KPI_DECODE") from None
    try:
        check(kpi["tier3_locked"] is kpi["btc_floor_held"] is True
              and kpi["matched_fills"] == count and kpi["partial_fills"] == int(adverse)
              and kpi["verdict"] == ("FAIL" if adverse else "PASS")
              and kpi.get("reason") == ("partial_or_rejected" if adverse else None)
              and kpi["unmatched_paper"] == kpi["unmatched_shadow"] == kpi["rejected"] == 0
              and kpi["min_fills"] == count and D(kpi["median_drift_bps"]) == 10, "KPI")
    except (KeyError, TypeError, ValueError, ArithmeticError):
        raise gate.Refusal("KPI_SCHEMA") from None


def reports(root, sim, adverse, rows, count):
    journal = root/"publisher"
    result = invoke(sim, root, "-paper-soak-kpi", root/"shadow.jsonl", journal/"paper.jsonl",
                    "--min-fills", str(count), "--evidence", journal/"evidence.json")
    check_kpi(result, adverse, count)
    raw = invoke(sim, root, "-barbell-drag-sim", root/"tape.json").stdout
    drag = packet.decode(raw)
    check(drag["tier3_locked"] is True and drag["owner_btc_floor"] == D(FLOOR)
          and len(drag["tiers"]) == 3, "DRAG")
    for tier in drag["tiers"]:
        check(tier["breaker_trips"] == int(adverse) and tier["within_10bps_kpi"] is True
              and tier["fills"] == count and tier["partial"] == tier["deferred"] == int(adverse), "TRIP")
        for bar, row in zip(tier["bars"], rows, strict=True):
            check(bar["ts_utc"] == row["at"] and bar["equity_usd"] == D(row["equity"])
                  and bar["inventory_btc"] == D(FLOOR) and bar["halted"] is row["breaker"]
                  and bar["etf"]["strategy_units"] == D(row["units"]), "DRAG_REPLAY")
    return result.stdout, raw


def reference_books(source):
    """Build both sizing modes at the reference allocation before sealing lifecycle hashes."""
    forward_dir = directory(source/"barbell-forward")
    lifecycle = directory(source/"barbell-lifecycle")
    audit = packet.stage.audit
    policy = dict(tier3_locked=True, route="ROUTE_SHADOW_ONLY", qualification="NOT_QUALIFIED")
    for capped, names, report in ((False, packet.stage.health.BARBELL_NAMES, "barbell.lifecycle.json"),
                                  (True, audit.CAPPED_NAMES, audit.CAPPED_REPORT)):
        books = []
        for mode, name in zip(("fixed", "invvol"), names, strict=True):
            row = dict(synthetic.receipt(mode == "invvol"), etf_cap=str(demo.CAP),
                       crypto_cap=str(demo.CAP), reserve_cash=str(demo.RESERVE))
            if capped:
                row.update(strategy="barbell500-lowvol-capped-core-"+mode, drawdown_episodes=[],
                           equity="500.00", max_dd_pct="0.000000", etf_held="", crypto_held="")
            pin = put(forward_dir/name, row, NOW)
            books.append(dict(policy, receipt_sha256=pin, mode=mode, verified=True, state="SHADOW",
                              action="OBSERVE", transitions=[]))
        doc = dict(policy, schema="gelt.barbell.lifecycle.v1", books=books,
                   **{k: row[k] for k in audit.GENERATION})
        put(lifecycle/report, encode(doc)+b"\n", NOW)


def decision(root, paper, sim, adverse, revision):
    rows, count, frozen, shadows = sessions(root, paper, adverse)
    soak, drag = reports(root, sim, adverse, rows, count)
    check(inventory(root/"publisher") == frozen and read(root/"shadow.jsonl") == shadows, "CHANGED_EVIDENCE")
    evidence = directory(root/"reports")
    source = directory(root/"shadow")
    synthetic.make_daily(source)
    reference_books(source)
    synthetic.make_options(source)
    rehearsal = directory(root/"rehearsal")
    cases = [demo.scenario(rehearsal, name, paper) for name in ("healthy", "loss", "missing_budget")]
    summary = dict(schema="gelt.paper.rehearsal.v1", synthetic=True, tier3_locked=True,
                   OwnerBTCFloor=FLOOR, planner="external_dry_run", scenarios=cases)
    hashes = {demo.SUMMARY: put(evidence/demo.SUMMARY, summary, NOW)}
    ready = packet.stage.evaluate(source, evidence/demo.SUMMARY, synthetic.NOW)
    for key, doc in (("readiness", morning.encoded(ready)), ("soak", soak), ("drag", drag)):
        name = packet.FILES[key]
        hashes[name] = put(evidence/name, doc, NOW)
    manifest = dict(schema="gelt.paper.packet2.inputs.v1", synthetic=True, tier3_locked=True,
                    as_of_utc=synthetic.NOW.strftime("%Y-%m-%dT%H:%M:%SZ"), route="ROUTE_SHADOW_ONLY",
                    OwnerBTCFloor=FLOOR, breaker_usd="425.00", sha256=hashes)
    pin = put(evidence/packet.MANIFEST, manifest, NOW)
    output = directory(root/"output")
    proc = subprocess.run([sys.executable, "-IS", packet.__file__, "--evidence-dir", evidence,
        "--manifest-sha256", pin, "--out-dir", output], cwd=root, env={}, capture_output=True,
        stdin=subprocess.DEVNULL, timeout=15)
    doc = packet.evaluate(evidence, pin)
    check(proc.stdout == packet.stage.canonical(doc)+b"\n", "PACKET_BYTES")
    holds = {k: v["reason"] for k, v in doc["gates"].items() if v["verdict"] != "PASS"}
    expected = {"soak": "schema", "drag": "drag_kpi_or_trip"} if adverse else {}
    check(proc.returncode == int(adverse) and not proc.stderr and holds == expected
          and doc["verdict"] == ("HOLD" if adverse else "PASS") and doc["activation"] is False
          and doc["signoff"]["status"] == "UNSIGNED" and doc["policy"]["tier3_locked"] is True
          and doc["sha256"] == {**hashes, packet.MANIFEST: pin}
          and read(output/(packet.OUTPUT+".json")) == proc.stdout
          and read(output/(packet.OUTPUT+".md")) == packet.markdown(doc), "PACKET")
    total = sum(D(row["accounting_drift_usd"]) for row in rows)
    return dict(git_rev=revision, sessions=rows, unique_orders=count,
                duplicates=len(frozen["paper.jsonl"].splitlines())-count,
                accounting_drift_usd=demo.cents(total), soak=decode(soak), packet2=doc)


def retain(root, report, out):
    # Only named, pinned inputs leave the scratch tree. No journals, markers or env stubs.
    entries = {Path("morning")}

    def copy(path, name, pin):
        raw = read(path)
        check(digest(raw) == pin, "CHANGED_ORIGINAL")
        out.write(name, raw)
        entries.add(name)

    for track in ("adverse", "healthy"):
        for day, row in zip(DAYS, report[track]["sessions"], strict=True):
            folder = root/track/day
            target = Path("sessions")/track/day
            projection = row["projection"]
            copy(folder/"publisher.json", target/"publisher.json", projection["publisher_sha256"])
            state = folder/"state"
            copy(state/"manifest.json", target/"manifest.json", projection["manifest_sha256"])
            manifest = decode(read(out.path/target/"manifest.json"))
            check(manifest["sleeve_budget_sha256"] == projection["seed_sha256"], "SEED")
            for name, field in (("snapshot.json", "snapshot"), ("receipt.json", "receipt"),
                                (BUDGET, "sleeve_budget")):
                copy(state/name, target/name, manifest[field+"_sha256"])
    for name in (packet.MANIFEST, *packet.FILES.values()):
        copy(root/"adverse"/"reports"/name, Path("adverse")/name, report["adverse"]["packet2"]["sha256"][name])

    # Let the actual morning producer retain the healthy packet and its original shadow tree.
    healthy = report["healthy"]["packet2"]
    proc = subprocess.run([sys.executable, "-IS", morning.__file__, "--git-rev", report["git_rev"],
        "--shadow-root", root/"healthy/shadow", "--packet2-dir", root/"healthy/reports",
        "--as-of-utc", healthy["as_of_utc"], "--manifest-sha256", healthy["sha256"][packet.MANIFEST],
        "--out-dir", out.path/"morning"], cwd=root, env={}, capture_output=True,
        stdin=subprocess.DEVNULL, timeout=30)
    check(proc.returncode == 0 and not proc.stderr and proc.stdout == read(out.path/"morning/morning.json")
          and read(out.path/"morning/reports"/(packet.OUTPUT+".json")) == morning.encoded(healthy),
          "MORNING")
    for key in ("readiness", "rehearsal"):
        name = packet.FILES[key]
        check(read(out.path/"adverse"/name) == read(out.path/"morning/packet2"/name), "MIXED_SOURCE")
    entries.update(out.folders.keys()-{Path(".")})
    out.check_tree(entries)
    out.write(Path("soak.json"), morning.encoded(report), before_publish=lambda tmp: out.check_tree(entries | {tmp}))


def drill(binaries, revision, destination):
    with localcontext() as ctx, tempfile.TemporaryDirectory(dir="/tmp", prefix="gelt-drill-") as tmp, \
            gate.root(str(binaries.absolute())) as folder, \
            demo.executable(f"/proc/self/fd/{folder}/gelt-barbell-paper") as paper, \
            demo.executable(f"/proc/self/fd/{folder}/gelt-execsim") as sim:
        ctx.prec = 60
        ctx.traps[Inexact] = True

        def verify_binaries():
            with gate.root(str(binaries.absolute())) as current:
                check(os.path.samestat(os.fstat(folder), os.fstat(current)), "BINARY_DIR")
                for fd, name in ((paper, "gelt-barbell-paper"), (sim, "gelt-execsim")):
                    info = os.fstat(fd)
                    entry = os.stat(name, dir_fd=current, follow_symlinks=False)
                    check(os.path.samestat(info, entry) and info.st_nlink == 1
                          and info.st_mode == stat.S_IFREG | 0o700, "BINARY")

        verify_binaries()
        root = Path(tmp)
        gate.private(root.lstat(), True)
        report = dict(synthetic=True, tier3_locked=True, OwnerBTCFloor=FLOOR, activation=False,
                      git_rev=revision, locks=morning.LOCKS.copy(),
                      adverse=decision(directory(root/"adverse"), paper, sim, True, revision),
                      healthy=decision(directory(root/"healthy"), paper, sim, False, revision))
        verify_binaries()
        if destination is not None:
            with ExitStack() as stack:
                stack.enter_context(gate.root(str(destination.parent)))
                retain(root, report, morning.bundle.Output(stack, destination))
        return report


def main(args):
    try:
        parser = morning.Parser(allow_abbrev=False, add_help=False)
        parser.add_argument("--bin-dir", required=True, action=morning.er20.Once)
        parser.add_argument("--git-rev", action=morning.er20.Once)
        parser.add_argument("--out-dir", action=morning.er20.Once)
        opts = parser.parse_args(args)
        check(opts.bin_dir, "ARGS")
        binaries = Path(opts.bin_dir).absolute()
        destination = None
        if opts.out_dir is not None:
            destination = verifier.path(opts.out_dir)
            check(destination != binaries and binaries not in destination.parents
                  and destination not in binaries.parents, "OVERLAP")
        report = drill(binaries, morning.revision(opts.git_rev), destination)
        sys.stdout.buffer.write(morning.encoded(report))
        return 0
    except (gate.Refusal, OSError, ValueError, TypeError, LookupError, ArithmeticError,
            AttributeError, RuntimeError, subprocess.SubprocessError):
        print("Synthetic soak refused", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
