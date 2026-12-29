"""Prepare an unsigned Owner Decision Packet #2 from frozen synthetic reports."""
import argparse
from datetime import date, datetime, timedelta
from decimal import Decimal
from fractions import Fraction
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import sys

# -IS omits the checkout from sys.path. Import only the reviewed file utilities.
sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location(
    "stage2_readiness", Path(__file__).resolve().parents[1]/"fleet"/"stage2_readiness.py")
stage = importlib.util.module_from_spec(spec)
spec.loader.exec_module(stage)
require = stage.require
FLOOR = "0.000207247"
FILES = {"readiness": "readiness.json", "rehearsal": "rehearsal-summary.json",
         "soak": "paper-soak-kpi.json", "drag": "barbell-drag.json"}
MANIFEST = "packet2-manifest.json"
OUTPUT = "owner-decision-packet2"
STOP = [
    "Stop on a missing approval, expiry, changed revision or hashes, a failed gate or unsafe evidence.",
    "Stop on stale inputs, heartbeat gaps, torn claims, pending or uncertain orders or unreconciled fills.",
    "Stop on median absolute drift above 10 bps, free cash below $50, equity at or below $425, "
    "a latched breaker, a BTC floor breach or any loss of shadow-only routing or Tier 3 lock.",
]
ROLLBACK = [
    "Block new grants and revoke any approval marker. Stop and disable any separately authorized timer. "
    "Stop the service and confirm both inactive. Marker removal alone cannot stop a running process.",
    "Preserve approvals, journals, hashes and errors. Stop and expiry leave GTC orders and uncertain holds "
    "outstanding. Reconcile the original account, client IDs, terminal states, partial fills, fees, holds "
    "and balances. Cancel only identified Paper orders with explicit authority. Never delete a claim to retry.",
    "Only with separate flatten authority, target zero strategy exposure. Preserve 0.000207247 BTC in both "
    "total and available units. Honor fees, the $10 crypto minimum and ETF sessions. Escalate dust, closures "
    "and unknown balances. Verify cash and positions independently before releasing holds.",
    "Keep live access locked, including options at any balance. Never clear a breaker on recovery. "
    "Record the incident and require renewed approval.",
]
CHECKLIST = [
    "Verify Packet #1 clearance and independently authenticate this manifest, revision and comparison set.",
    "Confirm the operator, Paper account identity, instruments, UTC window and rollback authority out of band.",
    "Review the $500 book, $225 per sleeve, $50 reserve, $425 breaker, BTC floor and 10 bps limit.",
    "Confirm quiescence, reconciliation and restart drills. Resolve every HOLD before reconsideration.",
    "Obtain separate explicit owner sign-off for Packet #2. This document grants no authority.",
]


def fields(obj, names):
    require(type(obj) is dict and obj.keys() == set(names.split()), "schema")


def count(n):
    require(type(n) is int and 0 <= n < 2**63, "invalid_count")
    return n


def utc(text):
    require(re.fullmatch(r"[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z", text), "utc")
    return datetime.strptime(text, "%Y-%m-%dT%H:%M:%SZ")


def decode(raw):
    def number(token):
        require(re.fullmatch(r"-?(?:0|[1-9][0-9]{0,39})[.][0-9]{0,159}[1-9]", token), "invalid_decimal")
        return Decimal(token)
    return json.loads(raw.decode("utf-8"), object_pairs_hook=stage.health.unique,
                      parse_float=number, parse_constant=number)


def manifest(doc):
    fields(doc, "schema as_of_utc synthetic tier3_locked route OwnerBTCFloor breaker_usd sha256")
    require(doc["schema"] == "gelt.paper.packet2.inputs.v1" and doc["synthetic"] is True, "not_synthetic")
    require(doc["tier3_locked"] is True and doc["route"] == "ROUTE_SHADOW_ONLY"
            and doc["OwnerBTCFloor"] == FLOOR and doc["breaker_usd"] == "425.00", "unsafe_policy")
    fields(doc["sha256"], " ".join(FILES.values()))
    require(all(re.fullmatch("[0-9a-f]{64}", v) for v in doc["sha256"].values()), "invalid_digest")
    return utc(doc["as_of_utc"])


def cents(s):
    require(re.fullmatch(r"-?(?:0|[1-9][0-9]{0,30})[.][0-9]{2}", s), "invalid_money")
    return Fraction(s)


def readiness(doc, clock):
    fields(doc, "schema as_of checks reasons activation rehearsal shadow barbell options "
                "healthcheck options_audit_health verdict")
    require(doc["schema"] == "gelt.stage2.readiness.v1" and doc["verdict"] == "READINESS_PASS"
            and doc["as_of"] == clock.date().isoformat() and doc["activation"] is False
            and doc["reasons"] == [] and doc["options_audit_health"] is True, "readiness_hold")
    fields(doc["checks"], "private_root shadow barbell options rehearsal stable_publications")
    fields(doc["healthcheck"], "shadow barbell")
    require(all(v is True for key in ("checks", "healthcheck") for v in doc[key].values()), "failed_check")
    shadow = doc["shadow"]
    fields(shadow, "tier3_locked owner_btc_floor books")
    require(shadow["tier3_locked"] is True and shadow["owner_btc_floor"] == FLOOR
            and 1 <= count(shadow["books"]) <= 16, "shadow_safety")
    fields(doc["barbell"], "fixed invvol")
    for book in doc["barbell"].values():
        fields(book, "v1_usd capped_core_usd delta_usd etf_changed crypto_changed v1_lifecycle lifecycle action")
        v1, capped = cents(book["v1_usd"]), cents(book["capped_core_usd"])
        require(min(v1, capped) > 425 and capped-v1 == cents(book["delta_usd"])
                and book["v1_lifecycle"] == book["lifecycle"] == "SHADOW" and book["action"] == "OBSERVE"
                and all(type(book[k]) is bool for k in ("etf_changed", "crypto_changed")), "barbell_safety")
    o = doc["options"]
    fields(o, "options_live_unlock_usd live_allocated reconciliation open_count closed_count "
              "equity_usd last_session terms")
    day, last = clock.date(), date.fromisoformat(o["last_session"])
    due = day - timedelta(days=int((clock.hour, clock.minute) < (21, 15)))
    while not stage.audit.session_day(due):
        due -= timedelta(days=1)
    require(o["last_session"] == last.isoformat() and due <= last <= day and stage.audit.session_day(last)
            and o["options_live_unlock_usd"] == "2500.00" and o["live_allocated"] == "0.00"
            and o["reconciliation"] == "RECONCILED" and o["terms"] == "VERIFIED_STANDARD_CONTRACTS"
            and 1 <= count(o["open_count"]) + count(o["closed_count"]) <= 3
            and re.fullmatch(r"[0-9]{1,32}(?:[.][0-9]{1,32})?", o["equity_usd"])
            and Decimal(o["equity_usd"]) > 0, "options_safety")
    fields(doc["rehearsal"], "planner status")
    require(doc["rehearsal"]["status"] == "synthetic" and doc["rehearsal"]["planner"] in
            ("python_only", "external_dry_run"), "rehearsal_missing")
    return doc["rehearsal"]


STATS = "matched_fills median_drift_bps p95_drift_bps max_drift_bps fee_delta_bps"


def soak_stats(group):
    def wire(s):
        require(len(s) <= 128 and re.fullmatch(r"-?(?:0|[1-9][0-9]*)[.][0-9]{12}", s), "soak_decimal")
        return Fraction(s)
    n, fees = count(group["matched_fills"]), wire(group["fee_delta_bps"])
    metrics = [group[k] for k in ("median_drift_bps", "p95_drift_bps", "max_drift_bps")]
    if not n:
        require(metrics == [None]*3 and fees == 0, "empty_group")
        return n, fees, None, None
    median, p95, high = map(wire, metrics)
    require(0 <= median <= p95 <= high and (n >= 20 or p95 == high)
            and (n != 2 or high <= 2*median + Fraction(1, 10**12))
            and (n != 1 or median == high), "soak_statistics")
    return n, fees, median, high


def rank_bounds(stats, group):
    """Lower and upper drift by rank, compressed so counts never size an allocation."""
    n, _, m, high = stats
    p95 = Fraction(group["p95_drift_bps"])
    if n == 1:
        return [(m, m, 1)]
    if n == 2:
        low = max(0, 2*m-high)
        return [(low, low, 1), (high, high, 1)]
    side, tail = (n-1)//2, n//20
    runs = [(0, m, side)]
    if n % 2:
        runs.append((m, m, 1))
    else:
        # The two central values sum to 2*m and the upper one cannot exceed p95.
        runs.extend([(max(0, 2*m-p95), m, 1), (m, min(2*m, p95), 1)])
    runs.extend([(m, p95, side-tail-1), (p95, p95, 1)])
    if tail:
        runs.extend([(p95, high, tail-1), (high, high, 1)])
    return runs


def pooled_quantiles(runs, n, bound):
    ordered = sorted((run[bound], run[2]) for run in runs)
    def ranked(k):
        for value, size in ordered:
            if k < size:
                return value
            k -= size
        raise stage.Hold("soak_partition")
    # SoakStats uses zero-based n-1-n/20 with integer division for p95.
    return Fraction(ranked((n-1)//2)+ranked(n//2), 2), ranked(n-1-n//20)


def soak(doc):
    fields(doc, STATS + " verdict min_fills by_sleeve by_side unmatched_shadow unmatched_paper "
           "partial_fills rejected tier3_locked btc_floor_held")
    require(doc["verdict"] == "PASS" and doc["tier3_locked"] is True and doc["btc_floor_held"] is True,
            "soak_not_proven")
    n, fees, median, high = soak_stats(doc)
    require(0 < count(doc["min_fills"]) <= n and median <= 10, "soak_kpi")
    p95 = Fraction(doc["p95_drift_bps"])
    require(all(count(doc[k]) == 0 for k in ("unmatched_paper", "unmatched_shadow", "partial_fills", "rejected")),
            "incomplete_orders")
    for key, groups in (("by_sleeve", "etf crypto"), ("by_side", "buy sell")):
        fields(doc[key], groups)
        for row in doc[key].values():
            fields(row, STATS)
        a, b = map(soak_stats, doc[key].values())
        # The producer independently rounds the three signed fee totals to 12 places.
        require(a[0]+b[0] == n and abs(a[1]+b[1]-fees) <= Fraction(1, 10**12)
                and max(x[3] for x in (a, b) if x[0]) == high, "soak_partition")
        if not min(a[0], b[0]):
            require(next(row for row in doc[key].values() if row["matched_fills"]) ==
                    {k: doc[k] for k in STATS.split()}, "soak_partition")
        else:
            require(min(a[2], b[2]) <= median <= max(a[2], b[2]), "soak_median")
            first, second = doc[key].values()
            runs = rank_bounds(a, first) + rank_bounds(b, second)
            # At most 1.5 last places in 2*median-max, plus half a place
            # in the reported overall quantile. The KPI itself remains exact.
            (lower, low95), (upper, high95) = (pooled_quantiles(runs, n, i) for i in (0, 1))
            tolerance = Fraction(2 if n > 2 else 1, 10**12)
            require(lower - tolerance <= median <= upper + tolerance
                    and lower <= 10 + Fraction(15, 10**13), "soak_median")
            require(low95 - tolerance <= p95 <= high95 + tolerance, "soak_p95")
    return dict(fills=n, median_bps=doc["median_drift_bps"])


def value(v):
    require(type(v) in (int, Decimal) and v >= 0, "drag_decimal")
    return Fraction(v)


def etf_open(at):
    # Match etfshadow.Calendar and dragSessions without consulting the host timezone.
    day = at.date()
    if not stage.audit.session_day(day):
        return False
    early = {"2025-07-03", "2025-11-28", "2025-12-24", "2026-11-27", "2026-12-24", "2027-11-26"}
    march, november = date(day.year, 3, 8), date(day.year, 11, 1)
    summer = march + timedelta(days=6-march.weekday()) <= day < november + timedelta(days=6-november.weekday())
    local = (at.hour - (4 if summer else 5))*60 + at.minute
    return 570 <= local < (780 if day.isoformat() in early else 960)


def trade(row, crypto, cash, units):
    status = row["status"]
    base = "status mid_usd price_usd filled_qty fee_usd drift_bps strategy_units"
    fields(row, base + {"HOLD": "", "DEFERRED": " side reason", "PARTIAL": " side", "FILLED": " side"}[status])
    mid, price, qty, fee, drift, after = (value(row[k]) for k in base.split()[1:])
    require(Fraction(1, 10**9) <= mid <= 10**12 and (qty*10**9).denominator == 1, "drag_units")
    if status in ("HOLD", "DEFERRED"):
        require(price == qty == fee == drift == 0 and after == units, "unfilled_trade")
        if status == "DEFERRED":
            reasons = {"NO_DEPTH", "CASH_OR_PRECISION", "COLLAR", "CRYPTO_MINIMUM" if crypto else "NYSE_CLOSED"}
            require(row["side"] in ("buy", "sell") and row["reason"] in reasons, "deferral")
        return cash, units, 0, 0, None
    require(row["side"] in ("buy", "sell") and 0 < qty <= 10**12 and price > 0, "fill")
    sign = 1 if row["side"] == "buy" else -1
    gross, ideal = qty*price, qty*mid
    spread = sign*(gross-ideal)
    require(spread >= 0 and fee < gross and drift*ideal == (spread+fee)*10000
            and (not crypto or min(gross, ideal) >= 10), "drag_fill_math")
    require(sign < 0 or units*mid+gross+fee <= 225, "sleeve_cap")
    cash -= sign*gross+fee
    require(cash >= 0 and after == units+sign*qty, "sleeve_conservation")
    return cash, after, spread, fee, drift


def tier(row, multiplier, clock, quotes):
    fields(row, "spread_multiplier fills partial deferred breaker_trips median_drift_bps p95_drift_bps "
                "max_drift_bps within_10bps_kpi spread_drag_usd fees_usd total_drag_usd bars")
    require(count(row["spread_multiplier"]) == multiplier and count(row["breaker_trips"]) == 0
            and row["within_10bps_kpi"] is True, "drag_kpi_or_trip")
    require(type(row["bars"]) is list and 2 <= len(row["bars"]) <= 512, "drag_bars")
    cash, units = [225, 225], [0, 0]
    tape, samples = [], []
    spread = fees = partial = deferred = 0
    for bar in row["bars"]:
        fields(bar, "ts_utc etf crypto cash_usd equity_usd inventory_btc halted")
        at = utc(bar["ts_utc"])
        mids = [value(bar[k]["mid_usd"]) for k in ("etf", "crypto")]
        require(2025 <= at.year <= 2027 and at <= clock and (not tape or at > tape[-1][0])
                and bar["halted"] is False, "halt_or_clock")
        tape.append((at, *mids))

        def equity():
            return 50 + sum(cash) + sum(q*p for q, p in zip(units, mids))
        require(equity() > 425, "breaker_open")
        for i, key in enumerate(("etf", "crypto")):
            item = bar[key]
            if i == 0 and item["status"] != "HOLD":
                require((item.get("reason") == "NYSE_CLOSED") == (not etf_open(at)), "etf_session")
            cash[i], units[i], cost, fee, drift = trade(item, i == 1, cash[i], units[i])
            require(equity() > 425, "breaker_after_trade")
            partial += item["status"] == "PARTIAL"
            deferred += item["status"] == "DEFERRED"
            spread += cost
            fees += fee
            if drift is not None:
                # On a common tape only the spread scales. Compare implied
                # half-spreads and fee rates wherever two tiers both filled.
                gross = value(item["price_usd"])*value(item["filled_qty"])
                quote = (abs(value(item["price_usd"])-mids[i])/multiplier, fee/gross)
                require(quotes.setdefault((at, key), quote) == quote, "mixed_drag_quotes")
                require(quote[0]*3 < mids[i], "invalid_spread")
                samples.append(drift)
        require(value(bar["inventory_btc"]) == Fraction(FLOOR)+units[1]
                and value(bar["cash_usd"]) == 50+sum(cash) and value(bar["equity_usd"]) == equity(),
                "drag_conservation")
    n = len(samples)
    require(count(row["fills"]) == n > 0 and count(row["partial"]) == partial
            and count(row["deferred"]) == deferred and value(row["spread_drag_usd"]) == spread
            and value(row["fees_usd"]) == fees and value(row["total_drag_usd"]) == spread+fees, "drag_totals")
    samples.sort()
    median = (samples[(n-1)//2]+samples[n//2])/2
    require(value(row["median_drift_bps"]) == median <= 10 and value(row["max_drift_bps"]) == samples[-1]
            and value(row["p95_drift_bps"]) == samples[n-1-n//20], "drag_statistics")
    return tape, format(Decimal(row["median_drift_bps"]), "f")


def drag(doc, clock):
    fields(doc, "schema tier3_locked owner_btc_floor tiers")
    require(doc["schema"] == "gelt.execsim.barbell_drag.v1" and doc["tier3_locked"] is True
            and value(doc["owner_btc_floor"]) == Fraction(FLOOR), "drag_policy")
    require(type(doc["tiers"]) is list and len(doc["tiers"]) == 3, "missing_tier")
    quotes = {}
    tapes, medians = zip(*(tier(t, i, clock, quotes) for i, t in enumerate(doc["tiers"], 1)))
    require(tapes[0] == tapes[1] == tapes[2], "mixed_drag_tapes")
    return dict(median_bps_1x_2x_3x=medians)


def inventory(evidence, root):
    evidence.directory(root)
    with stage.health.publication_directory(root) as parent:
        fd = os.open(".", os.O_RDONLY | os.O_DIRECTORY, dir_fd=parent)
        try:
            with os.scandir(fd) as entries:
                for entry in entries:
                    require(entry.name in {MANIFEST, *FILES.values()}, "unexpected_input")
        finally:
            os.close(fd)


def evaluate(root, pin):
    evidence = stage.Evidence()
    gates, hashes = {}, {}
    packet = dict(schema="gelt.paper.decision_packet2.v1", synthetic=True, activation=False, policy=None,
                  as_of_utc=None, gates=gates, sha256=hashes, stop=STOP, rollback=ROLLBACK,
                  signoff=dict(status="UNSIGNED", checklist=CHECKLIST))

    def gate(key, check):
        try:
            result = check()
            gates[key] = dict(verdict="PASS")
            return result
        except stage.ERRORS as exc:
            reason = str(exc) if isinstance(exc, stage.Hold) else "unreadable_or_malformed"
            gates[key] = dict(verdict="HOLD", reason=reason)
            return None

    def read(name, expected):
        hashes[name] = None
        raw = evidence.read(root/name, 4 << 20 if name == FILES["drag"] else 64 << 10)
        hashes[name] = hashlib.sha256(raw).hexdigest()
        require(hashes[name] == expected, "sha256_mismatch")
        return decode(raw)

    def frozen():
        doc = read(MANIFEST, pin)
        at = manifest(doc)
        packet["as_of_utc"] = doc["as_of_utc"]
        packet["policy"] = {k: doc[k] for k in ("tier3_locked", "route", "OwnerBTCFloor", "breaker_usd")}
        return doc["sha256"], at

    gate("directory", lambda: inventory(evidence, root))
    bindings = gate("manifest", frozen)
    expected, clock = bindings if bindings else ({}, None)

    def verify(key):
        path = FILES[key]
        doc = read(path, expected.get(path))
        if key == "readiness":
            return readiness(doc, clock)
        if key == "rehearsal":
            # Reuse the exact FLEET-829 scenario contract, with identity rechecked on the second read.
            return stage.rehearsal(evidence, root/path)
        if key == "soak":
            return soak(doc)
        return drag(doc, clock)

    results = {key: gate(key, lambda: verify(key)) for key in FILES}
    gate("rehearsal_binding", lambda: require(results["rehearsal"] is not None
         and results["readiness"] == results["rehearsal"], "missing_or_mixed_rehearsal"))
    gate("stable_inputs", evidence.verify)
    packet["metrics"] = {k: results[k] for k in ("soak", "drag")}
    packet["verdict"] = "PASS" if all(g["verdict"] == "PASS" for g in gates.values()) else "HOLD"
    return packet


def markdown(p):
    lines = [f"# Owner Decision Packet #2 · {p['verdict']}", "",
             f"Synthetic only · {p['as_of_utc'] or 'unverified time'} · unsigned · no activation", "",
             "| Gate | Result | SHA-256 |", "|---|---|---|"]
    for key, row in p["gates"].items():
        name = MANIFEST if key == "manifest" else FILES.get(key)
        result = " ".join(row.values())
        lines.append(f"| {key} | {result} | {p['sha256'].get(name) or '—'} |")
    if p["policy"]:
        policy = p["policy"]
        lines.append(f"\nFrozen policy · Tier 3 locked · {policy['route']} · BTC floor "
                     f"{policy['OwnerBTCFloor']} · breaker ${policy['breaker_usd']}")
    s, d = p["metrics"]["soak"], p["metrics"]["drag"]
    if s:
        lines.append(f"\nSoak · {s['fills']} matches · median {s['median_bps']} bps")
    if d:
        lines.append("\nDrag medians at 1×, 2×, 3× · " + " / ".join(d["median_bps_1x_2x_3x"]) + " bps")
    lines += ["", "## Stop", "", *("- "+item for item in STOP), "", "## Rollback", ""]
    lines += [f"{i}. {item}" for i, item in enumerate(ROLLBACK, 1)]
    lines += ["", "## Owner sign-off pending", "", *("- [ ] "+item for item in CHECKLIST)]
    return ("\n".join(lines)+"\n").encode()


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--evidence-dir", type=Path, required=True)
    parser.add_argument("--manifest-sha256")
    parser.add_argument("--out-dir", type=Path, required=True)
    args = parser.parse_args(argv)
    root, out = args.evidence_dir.absolute(), args.out_dir.absolute()
    packet = evaluate(root, args.manifest_sha256)
    try:
        stage.publish([(out/(OUTPUT+".json"), stage.canonical(packet)+b"\n"),
                       (out/(OUTPUT+".md"), markdown(packet))], root, None,
                      allow_missing_root=packet["verdict"] == "HOLD")
    except stage.ERRORS:
        packet["gates"]["publication"] = dict(verdict="HOLD", reason="unsafe_or_unwritable")
        packet["verdict"] = "HOLD"
    sys.stdout.buffer.write(stage.canonical(packet)+b"\n")
    return int(packet["verdict"] != "PASS")


if __name__ == "__main__":
    sys.exit(main())
