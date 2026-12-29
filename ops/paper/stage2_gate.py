#!/usr/bin/env python3
"""Verify frozen synthetic Stage 2 reports for unsigned owner review only."""
from contextlib import ExitStack
from decimal import Decimal
import importlib.util
import json
import os
from pathlib import Path
import re
import sys
import unicodedata

sys.dont_write_bytecode = True
HERE = Path(__file__).resolve().parent


def load(path):
    spec = importlib.util.spec_from_file_location(path.stem, path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


morning = load(HERE.parent/"fleet"/"morning_pipeline.py")
private = load(HERE/"preflight.py")
bundle, packet, stage = morning.bundle, morning.packet, morning.stage
ERRORS = stage.ERRORS + (private.Refusal,)
SOURCES = dict(morning="morning/morning.json", soak="soak.json", healthcheck="healthcheck.json")
LOCKS = dict(tier3_locked=True, owner_btc_floor="0.000207247", etf_cap="225.00",
             crypto_cap="225.00", reserve_cash="50.00", breaker_usd="425.00", drift_bps=10)
DAYS = ("2025-06-26", "2025-06-27", "2025-06-30", "2025-07-01", "2025-07-02")
READY = "READY_FOR_OWNER_REVIEW"
JSON, MD = Path("stage2-gate.json"), Path("stage2-gate.md")
GATES = ("inputs", "pins", "revision", "locks", "morning", "options", "adverse", "healthy",
         "healthcheck", "redaction", "integrity", "publication")


def check(ok):
    stage.require(ok, "invalid_evidence")


def exact(actual, expected):
    # JSON booleans must never compare equal to integer counts or vice versa.
    check(stage.canonical(actual) == stage.canonical(expected))


def digest(value, length=64):
    check(re.fullmatch(f"[0-9a-f]{{{length}}}", value) and value != "0"*length)
    return value


class SensitiveField(ValueError):
    pass


def clean(ok):
    if not ok:
        raise SensitiveField


def scan(value):
    if isinstance(value, dict):
        for key, item in value.items():
            scan(key)
            clean(re.sub("[^a-z0-9]", "", key.casefold()) not in {"auth", "authorization", "env"})
            if key in {"activation", "tier3_locked"}:
                check(item is (key == "tier3_locked"))
            scan(item)
    elif isinstance(value, list):
        for item in value:
            scan(item)
    elif isinstance(value, str):
        token = re.sub("[^a-z0-9]", "", unicodedata.normalize("NFKC", value).casefold())
        clean(not re.search("apca|apikey|accesskey|secret|bearer|password|passwd|credential|"
                            "token|privatekey|authorizationheader|authtoken|environ|dotenv", token))
        clean(not re.search(r"\$\{?[A-Za-z_]|\b[A-Z][A-Z0-9_]*=|(?i:authorization\s*:)", value))


class Evidence(stage.Evidence):
    """Remember every admitted name. Never open unlisted files to discover their type."""

    def directory(self, path):
        if path not in self.seen:
            with private.root(str(path)) as fd:
                self.remember(path, os.fstat(fd))
        return super().directory(path)

    def read(self, path, limit=4 << 20):
        raw = super().read(path, limit)
        if path.suffix == ".json":
            scan(json.loads(raw.decode(), object_pairs_hook=stage.health.unique,
                            parse_float=Decimal, parse_constant=lambda _: check(False)))
        return raw

    def inventory(self):
        for folder in {p.parent for p in self.seen if p.parent in self.seen}:
            with private.root(str(folder)) as fd:
                check(private.names(fd, 512) == {p.name for p in self.seen if p.parent == folder})
        self.verify()


def shadow(e, folder, stamp, seal):
    # Use the producer's fixed name selection, never paths from an untrusted manifest.
    frozen = bundle.Frozen(folder)
    frozen.evidence = e
    e.directory(folder)
    now, _ = bundle.shadow_inputs(frozen, stamp)
    packet.fields(seal, "schema as_of_utc files")
    check(seal["schema"] == "gelt.shadow.bundle.v1" and seal["as_of_utc"] == stamp
          and seal["files"].keys() == {str(p) for p in frozen.files})
    for name, copied in frozen.files.items():
        original = seal["files"][str(name)]
        packet.fields(original, "st_dev st_ino st_mtime_ns st_size sha256")
        for key in ("sha256", "st_size", "st_mtime_ns"):
            exact(original[key], copied[key])
        for key in ("st_dev", "st_ino"):
            packet.count(original[key])
        if name.parent == Path("barbell-forward"):
            doc = stage.decode(e.read(folder/name))
            check(all(doc[k] == LOCKS[k] for k in ("etf_cap", "crypto_cap", "reserve_cash")))
    return now


def morning_bundle(e, folder, doc):
    packet.fields(doc, "schema verdict failed_stage as_of_utc er20_mode signoff activation "
                  "tier3_locked route status stages git_rev locks")
    stamp, mode = doc["as_of_utc"], doc["er20_mode"]
    check(packet.utc(stamp).date().isoformat() < "2025-09-11")
    check(doc["schema"] == "gelt.morning.pipeline.v1" and doc["verdict"] == "PASS"
          and doc["failed_stage"] is None and doc["signoff"] == "UNSIGNED"
          and doc["route"] == "ROUTE_SHADOW_ONLY" and doc["status"] == "NOT_QUALIFIED"
          and doc["stages"].keys() == set(morning.STAGES))
    check(e.read(folder/morning.MD) == morning.markdown(doc))
    reports, inputs = folder/"reports", folder/"packet2"

    def bound(key, path):
        raw = e.read(path)
        exact(doc["stages"][key], dict(verdict="PASS", sha256=bundle.sha(raw)))
        return raw

    seal = stage.decode(bound("shadow_export", folder/"shadow"/bundle.MANIFEST))
    now = shadow(e, folder/"shadow", stamp, seal)
    manifest = packet.decode(bound("packet_export", inputs/packet.MANIFEST))
    check(packet.manifest(manifest) == packet.utc(stamp))
    ready = bound("readiness", reports/"readiness.json")
    check(ready == e.read(inputs/"readiness.json") == morning.encoded(
        stage.evaluate(folder/"shadow", inputs/"rehearsal-summary.json", now)))
    if mode is None:
        exact(doc["stages"]["er20"], dict(verdict="NOT_RUN", sha256=None))
    else:
        index = morning.er20.MODES.index(mode)
        forward = folder/"forward"
        for names in (stage.health.BARBELL_NAMES, stage.audit.CAPPED_NAMES, morning.er20.ER_NAMES):
            name = names[index]
            raw = e.read(forward/name)
            if names != morning.er20.ER_NAMES:
                check(raw == e.read(folder/"shadow"/"barbell-forward"/name))
            receipt = packet.decode(raw)
            check(receipt["etf_cap"] == receipt["crypto_cap"] == "225.00")
        companion = morning.er20.audit(forward, mode, stamp[:10]+"T00:00:00Z")
        check(bound("er20", reports/"er20.json") == morning.encoded(companion))
    decision = bound("packet2", reports/(packet.OUTPUT+".json"))
    return packet.decode(ready), decision


def kpi(doc, adverse):
    count = 4 if adverse else 5
    fields = packet.STATS+" verdict min_fills by_sleeve by_side unmatched_shadow unmatched_paper " \
        "partial_fills rejected tier3_locked btc_floor_held"
    packet.fields(doc, fields+(" reason" if adverse else ""))
    check(doc["tier3_locked"] is doc["btc_floor_held"] is True
          and doc["verdict"] == ("FAIL" if adverse else "PASS")
          and doc.get("reason") == ("partial_or_rejected" if adverse else None)
          and packet.count(doc["min_fills"]) == count
          and packet.count(doc["partial_fills"]) == int(adverse))
    for key in ("rejected", "unmatched_shadow", "unmatched_paper"):
        check(packet.count(doc[key]) == 0)
    groups = [doc]
    for key, names in (("by_sleeve", "etf crypto"), ("by_side", "buy sell")):
        packet.fields(doc[key], names)
        for name in names.split():
            group = doc[key][name]
            packet.fields(group, packet.STATS)
            groups.append(group)
    for group, fills in zip(groups, (count, count, 0, 3, count-3), strict=True):
        n, fees, median, high = packet.soak_stats(group)
        check(n == fills and fees == 0 and (not n or median == high == 10))


def opening(e, folder, row, before, mark, target):
    # These are the five original synthetic inputs, never an approval or environment file.
    projection = row["projection"]
    packet.fields(projection, "publisher_sha256 manifest_sha256 seed_sha256 current")

    def pinned(name, pin):
        raw = e.read(folder/name, 64 << 10)
        check(bundle.sha(raw) == digest(pin))
        return packet.decode(raw)

    manifest = pinned("manifest.json", projection["manifest_sha256"])
    packet.fields(manifest, "origin OwnerBTCFloor route tier3_locked receipt_sha256 snapshot_sha256 sleeve_budget_sha256")
    private.locked(manifest)
    check(manifest["origin"] == private.ORIGIN and manifest["OwnerBTCFloor"] == packet.FLOOR
          and manifest["sleeve_budget_sha256"] == projection["seed_sha256"])
    receipt = pinned("receipt.json", manifest["receipt_sha256"])
    snapshot = pinned("snapshot.json", manifest["snapshot_sha256"])
    private.planner_inputs(receipt, snapshot, private.timestamp(row["at"]))
    check(receipt["strategy"] == private.CAPPED and receipt["crypto_cap"] == "225.00"
          and receipt["etf_cap"] == ("225.00" if row["breaker"] else target)
          and receipt["etf_held"] == "GLD" and receipt["crypto_held"] == ""
          and receipt["drawdown_episodes"] == [] and snapshot["at"] == row["at"])
    cost, market = before*150, before*mark
    coins = [dict(symbol="BTC/USD", qty=packet.FLOOR, available=packet.FLOOR, price="100000.000000000")]
    lots = []
    if before:
        coins.append(dict(symbol="GLD", qty=f"{before:.9f}", available=f"{before:.9f}", price=f"{mark:.9f}"))
        lots.append(dict(symbol="GLD", qty=str(before.normalize()), cost_basis_usd=f"{cost:.2f}"))
    check(snapshot["positions"] == coins and not snapshot.get("pending_buys")
          and Decimal(snapshot["free_cash"]) == 100000-Decimal(packet.FLOOR)*100000-cost
          and Decimal(snapshot["equity"]) == 100000-cost+market)
    ledger = dict(initial_usd="500.00", realized_pnl_usd="0.00", fees_paid_usd="0.00", positions=lots)
    summary = dict(virtual_cash=f"{500-cost:.2f}", virtual_equity="500.00") if before else {}
    exact(pinned("publisher.json", projection["publisher_sha256"]), dict(ledger, **summary))
    if before == 1:
        lots[0]["qty"] = "1.0"
    exact(pinned(private.BUDGET, projection["seed_sha256"]), ledger)
    exact(projection["current"], dict(initial_usd="500.00", realized_pnl_usd="0.00",
          fees_paid_usd="0.00", cost_basis_usd=f"{cost:.2f}", market_value_usd=f"{market:.2f}",
          virtual_cash=f"{500-cost:.2f}", virtual_equity=f"{500-cost+market:.2f}"))


def sessions(e, folder, run, adverse, drag):
    packet.fields(run, "git_rev sessions unique_orders duplicates accounting_drift_usd soak packet2")
    count = 4 if adverse else 5
    check(packet.count(run["unique_orders"]) == count and packet.count(run["duplicates"]) == 0
          and run["accounting_drift_usd"] == "0.00" and type(run["sessions"]) is list)
    positions = ("1", "1.25", "1.5", "1.5", "0") if adverse else ("1", "1.5", "1", "1.5", "1")
    packet.fields(drag, "schema tier3_locked owner_btc_floor tiers")
    check(drag["schema"] == "gelt.execsim.barbell_drag.v1" and drag["tier3_locked"] is True
          and drag["owner_btc_floor"] == Decimal(packet.FLOOR) and len(drag["tiers"]) == 3)
    for i, tier in enumerate(drag["tiers"], 1):
        packet.fields(tier, "spread_multiplier fills partial deferred breaker_trips median_drift_bps "
                      "p95_drift_bps max_drift_bps within_10bps_kpi spread_drag_usd fees_usd total_drag_usd bars")
        for key in ("median_drift_bps", "p95_drift_bps", "max_drift_bps", "spread_drag_usd", "fees_usd", "total_drag_usd"):
            check(packet.value(tier[key]) == 0)
        check(packet.count(tier["spread_multiplier"]) == i and tier["within_10bps_kpi"] is True
              and packet.count(tier["fills"]) == count and len(tier["bars"]) == 5)
        for key in ("breaker_trips", "partial", "deferred"):
            check(packet.count(tier[key]) == int(adverse))
    before = Decimal(0)
    for i, (day, row, units) in enumerate(zip(DAYS, run["sessions"], positions, strict=True)):
        packet.fields(row, "at units equity breaker crash_replayed intent accounting_drift_usd "
                      "projection preflight health")
        closed, stopped, partial = adverse and i == 3, adverse and i >= 3, adverse and i == 1
        at = day+("T21:00:00Z" if closed else "T13:30:00Z")
        check(row["at"] == at and row["units"] == units and row["breaker"] is stopped
              and row["crash_replayed"] is partial and row["accounting_drift_usd"] == "0.00"
              and row["preflight"] == ("BREAKER" if closed else "READY")
              and row["health"] == ("BREAKER" if stopped else "HEALTHY")
              and row["equity"] == ("425.00" if closed else "500.00"))
        target = "0.00" if stopped else "225.00" if partial else f"{Decimal(units)*150:.2f}"
        mark = 100 if closed else 150
        opening(e, folder/day, row, before, mark, target)
        intent = row["intent"]
        exact(intent, dict(sleeve="etf", symbol="GLD", target_usd=target, priority_flatten=stopped,
                           **({"deferred": "NYSE_CLOSED"} if closed else {"order": intent["order"]})))
        if not closed:
            delta = Decimal(target)-before*150
            side = "buy" if delta > 0 else "sell"
            identity = "|".join((day+"T00:00:00Z", "etf", "GLD", side, bundle.sha(target.encode())))
            size = dict(notional=f"{delta:.2f}") if delta > 0 else dict(qty=f"{-delta/150:.9f}")
            exact(intent["order"], dict(client_order_id="bb-"+bundle.sha(identity.encode())[:40],
                  symbol="GLD", side=side, type="market", time_in_force="day", **size))
        for tier in drag["tiers"]:
            bar = tier["bars"][i]
            packet.fields(bar, "ts_utc etf crypto cash_usd equity_usd inventory_btc halted")
            cash = 500-Decimal(units)*150
            etf, btc = bar["etf"], bar["crypto"]
            check(packet.value(bar["cash_usd"]) == cash and packet.value(etf["mid_usd"]) == mark
                  and packet.value(btc["mid_usd"]) == 100000 and btc["status"] == "HOLD"
                  and packet.value(etf["filled_qty"]) == abs(Decimal(units)-before)
                  and etf["side"] == ("buy" if Decimal(units) > before else "sell")
                  and etf.get("reason") == ("NYSE_CLOSED" if closed else None))
            for trade, crypto in ((btc, True), (etf, False)):
                after = 0 if crypto else Decimal(units)
                _, held, spread, fee, _ = packet.trade(trade, crypto, 225, 0 if crypto else packet.value(before))
                check(held == after and spread == fee == 0)
            check(bar["ts_utc"] == at and bar["halted"] is stopped
                  and bar["inventory_btc"] == Decimal(packet.FLOOR)
                  and bar["equity_usd"] == Decimal(row["equity"])
                  and packet.value(bar["etf"]["strategy_units"]) == Decimal(units)
                  and bar["etf"]["status"] == ("DEFERRED" if closed else "PARTIAL" if partial else "FILLED"))
        before = Decimal(units)
    if adverse:
        check(row["projection"]["publisher_sha256"] == run["sessions"][3]["projection"]["publisher_sha256"])


def track(e, root, run, doc, decision, adverse):
    folder = root/("adverse" if adverse else "morning/packet2")
    expected = run["packet2"]
    pin = digest(expected["sha256"][packet.MANIFEST])
    for name in (packet.MANIFEST, *packet.FILES.values()):
        check(bundle.sha(e.read(folder/name)) == expected["sha256"][name])
    actual = packet.evaluate(folder, pin)
    exact(actual, expected)
    holds = {k: v["reason"] for k, v in actual["gates"].items() if v["verdict"] != "PASS"}
    check(holds == ({"soak": "schema", "drag": "drag_kpi_or_trip"} if adverse else {})
          and actual["verdict"] == ("HOLD" if adverse else "PASS")
          and actual["as_of_utc"] == doc["as_of_utc"] and actual["activation"] is False
          and actual["signoff"]["status"] == "UNSIGNED")
    if adverse:
        for key in ("readiness", "rehearsal"):
            name = packet.FILES[key]
            check(e.read(folder/name) == e.read(root/"morning/packet2"/name))
    else:
        check(decision == morning.encoded(actual)
              and e.read(root/"morning/reports"/(packet.OUTPUT+".md")) == packet.markdown(actual))
    exact(packet.decode(e.read(folder/packet.FILES["soak"])), run["soak"])
    kpi(run["soak"], adverse)
    evidence = root/"sessions"/("adverse" if adverse else "healthy")
    e.directory(evidence.parent)
    e.directory(evidence)
    sessions(e, evidence, run, adverse, packet.decode(e.read(folder/packet.FILES["drag"])))


def evaluate(args, e, report):
    gates = report["gates"]
    current = "inputs"
    try:
        root = args.root
        e.directory(root)
        raw = {k: e.read(root/name) for k, name in SOURCES.items()}
        docs = {k: packet.decode(data) for k, data in raw.items()}
        doc, soak, health = (docs[k] for k in SOURCES)
        gates[current] = "PASS"

        current = "pins"
        hashes = {k: bundle.sha(data) for k, data in raw.items()}
        for key, value in hashes.items():
            check(value == digest(getattr(args, key+"_sha256")))
        report["sha256"] = hashes
        gates[current] = "PASS"

        current = "revision"
        rev = digest(doc["git_rev"], 40)
        for item in (soak, soak["adverse"], soak["healthy"], health):
            check(item["git_rev"] == rev)
        report["git_rev"] = rev
        gates[current] = "PASS"

        current = "locks"
        for item in docs.values():
            check(item["tier3_locked"] is True and item["activation"] is False)
            exact(item["locks"], LOCKS)
        packet.fields(soak, "git_rev locks synthetic tier3_locked OwnerBTCFloor activation adverse healthy")
        check(soak["OwnerBTCFloor"] == packet.FLOOR and soak["synthetic"] is True)
        gates[current] = "PASS"

        report["locks"] = doc["locks"]

        current = "morning"
        ready, decision = morning_bundle(e, root/"morning", doc)
        gates[current] = "PASS"

        current = "options"
        packet.readiness(ready, packet.utc(doc["as_of_utc"]))
        report["options"] = dict(status="shadow_only", options_live_unlock_usd=ready["options"]["options_live_unlock_usd"])
        gates[current] = "PASS"

        for current in ("adverse", "healthy"):
            track(e, root, soak[current], doc, decision, current == "adverse")
            gates[current] = "PASS"

        current = "healthcheck"
        last = soak["healthy"]["sessions"][-1]
        exact(health, dict(healthy=True, git_rev=rev, tier3_locked=True, activation=False, locks=LOCKS,
              morning_sha256=hashes["morning"], soak_sha256=hashes["soak"],
              manifest_sha256=last["projection"]["manifest_sha256"]))
        gates[current] = "PASS"

        current = "integrity"
        e.inventory()
        gates["redaction"] = gates[current] = "PASS"
        report["verdict"] = READY
    except SensitiveField:
        gates["redaction"] = "FAIL"
    except ERRORS:
        gates[current] = "FAIL"


def markdown(report):
    lines = ["# Stage 2 · "+report["verdict"], "", "UNSIGNED · No activation or spending authority.",
             "", "| Gate | Result |", "|---|---|"]
    lines.extend(f"| {key} | {report['gates'][key]} |" for key in GATES)
    if report["locks"]:
        lines.extend(["", "Tier 3 locked · 0.000207247 BTC floor · $225 per sleeve · "
                      "$50 reserve · $425 breaker · 10 bps limit."])
    if report["options"]:
        lines.extend(["", "Options · shadow_only · unlock threshold $2500.00 · zero allocation."])
    if report["git_rev"]:
        lines.extend(["", "Revision · "+report["git_rev"]])
    lines.extend(f"\n{key} SHA-256 · {value}" for key, value in report["sha256"].items())
    return ("\n".join(lines)+"\n").encode()


def publish(out, e, report):
    report["gates"]["publication"] = "PASS"
    brief, raw = markdown(report), morning.encoded(report)

    def verify(*entries):
        out.check_tree(set(entries))
        if report["verdict"] == READY:
            e.verify()
        for path, expected in ((MD, brief), (JSON, raw)):
            if path in entries:
                check(stage.Evidence().read(out.path/path) == expected)

    try:
        out.write(MD, brief, before_publish=lambda tmp: verify(tmp))
        out.write(JSON, raw, before_publish=lambda tmp: verify(MD, tmp))
        verify(MD, JSON)
    except ERRORS:
        for name in (JSON, MD):
            stage.discard(out.folders[Path(".")], name.name)
        raise


def path(value):
    check(value.startswith("/") and all(part and not part.startswith(".") and
          "holdout" not in part.casefold() and part.casefold() != private.MARKER.casefold()
          for part in value.split("/")[1:]))
    return bundle.checked_path(value)


def main(argv=None):
    report = dict(schema="gelt.paper.stage2_gate.v1", verdict="HOLD", signoff="UNSIGNED",
                  activation=False, git_rev=None, sha256={}, options=None, locks=None,
                  gates=dict.fromkeys(GATES, "HOLD"))
    parser = morning.Parser(description=__doc__, allow_abbrev=False, add_help=False)
    for key in ("evidence-dir", "out-dir", *(k+"-sha256" for k in SOURCES)):
        parser.add_argument("--"+key, action=morning.er20.Once, required=True)
    try:
        args = parser.parse_args(argv)
        args.root, destination = path(args.evidence_dir), path(args.out_dir)
        with private.root(str(args.root)) as fd:
            private.private(os.fstat(fd), True)
        check(destination != args.root and destination not in args.root.parents
              and args.root not in destination.parents)
    except ERRORS:
        report["gates"]["inputs"] = "FAIL"
    else:
        try:
            with ExitStack() as stack:
                stack.enter_context(private.root(str(destination.parent)))
                out = bundle.Output(stack, destination)
                e = Evidence()
                evaluate(args, e, report)
                publish(out, e, report)
        except ERRORS:
            report["gates"]["publication"] = "FAIL"
            report["verdict"] = "HOLD"
    print(stage.canonical(report).decode())
    return int(report["verdict"] != READY)


if __name__ == "__main__":
    sys.exit(main())
