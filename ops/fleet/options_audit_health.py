"""Offline options audit, barbell lifecycle and Cobalt contracts for healthcheck.py."""
from datetime import date, datetime, timedelta, timezone
from fractions import Fraction
from pathlib import Path
import hashlib
import json
import os
import stat
import re


UNITS = {
    "gelt-barbell-lifecycle.service": "b83b0a462589c8366e467acd2ded81479f0c19155edb888ec27d595f5566ec1c",
    "gelt-barbell-lifecycle.timer": "528ee3946ae896f8be46e1d6bfaf34240308fb41eff1db5c4a515c9c5b45f941",
    "gelt-options-snapshot.service": "1d8eff263be5d2093e365453e8a9412c3c1c505d7cff6d551cac77c529455e03",
    "gelt-options-audit.service": "02e8a661bff12d2f07e0e1928d129e9d9a9978e0d38d1c7c242820b023e5b9d8",
    "gelt-options-audit.timer": "772832f51523befc13f94dbc6bc99244204b43ecac440a399a581136cfd0bdf4",
    "gelt-shadow-cobalt.service": "83ee35493d1d245f715f028f9c40a9e5473ed1d1042427b8e58b316d9c614986",
}

COBALT_SETTINGS = (
    ("ETF_FORWARD", "etf-forward/etf.forward.json"),
    ("OPTIONS_DIR", "options-snapshots"),
    ("ETF_LOWVOL", "etf-forward/etf.lowvol.forward.json"),
    ("BENCH_SUMMARY", "bench/cobalt.bench.json"),
    ("BARBELL_FORWARD", "barbell-forward/barbell.forward.json"),
    ("BARBELL_INVVOL", "barbell-forward/barbell.invvol.forward.json"),
    ("LEADERBOARD", "bench/barbell500-unified-trainval-leaderboard.json"),
    ("OPTIONS_AUDIT", "options-audit/options.audit.json"),
)


def cobalt_command(raw):
    """Guard the complete cleared environment and install target even after a repin."""
    flags = " ".join(f'"GELT_COBALT_{key}=%h/.local/state/gelt-shadow/{leaf}"'
                     for key, leaf in COBALT_SETTINGS)
    command = (f"ExecStart=/usr/bin/env -i {flags} ./gelt-shadow-fleet -op serve-cobalt "
               "-addr 127.0.0.1:8090 -fleet state/forward/current/fleet.export.json "
               "-lifecycle state/forward/current/snapshot.json")
    return (raw.count(b"GELT_COBALT_") == len(COBALT_SETTINGS) and raw.count(b"ExecStart=") == 1
            and command.encode() in raw.splitlines() and raw.count(b"[Install]") == 1
            and raw.count(b"WantedBy") == 1 and raw.endswith(b"\n[Install]\nWantedBy=default.target\n"))


PUBLICATIONS = (("options_audit", "options.audit.json", 64 << 10),
                ("options_observed_at", "observed-at.txt", 32 << 10),
                ("options_ledger", "options.ledger.json", 512 << 10))


# Optional fixture companion. The three scheduled publications and their
# consumers (including stage2_readiness) retain the original contract.
CALIBRATION = ("options_calibration", "options.calibration.json", 16 << 10)


def check(root, publication_directory, excluded=None):
    """A collector may precede the first audit. A published audit requires its ledger."""
    files = {}
    checks = {}
    opened = False
    try:
        with publication_directory(root / "options-audit") as fd:
            opened = True
            folder = os.fstat(fd)
            if folder.st_mode != stat.S_IFDIR | 0o700 or folder.st_uid != os.geteuid():
                raise ValueError("unsafe audit directory")
            for key, name, limit in (*PUBLICATIONS, CALIBRATION):
                try:
                    info = os.stat(name, dir_fd=fd, follow_symlinks=False)
                except FileNotFoundError:
                    continue
                files[name] = info
                checks[key] = (info.st_mode == stat.S_IFREG | 0o600 and info.st_uid == os.geteuid()
                               and info.st_nlink == 1 and 0 < info.st_size <= limit
                               and (excluded is None or not os.path.samestat(info, excluded)))
            if "options_calibration" in checks:
                try:
                    checks["options_calibration"] = (
                        checks["options_calibration"] and checks.get("options_audit", False)
                        and checks.get("options_observed_at", False)
                        and calibration_check(root, fd, files, publication_directory, excluded))
                except (OSError, ValueError, KeyError, TypeError, ArithmeticError, RuntimeError):
                    # Fail the optional check without masking independent ledger evidence.
                    checks["options_calibration"] = False
            if "options_audit" in checks or "options_ledger" in checks:
                checks["options_ledger"] = (all(checks.get(k) for k, _, _ in PUBLICATIONS)
                                            and ledger_check(root, fd, files, publication_directory, excluded))
                with publication_directory(root / "options-audit") as current:
                    if (not unchanged(folder, os.fstat(current)) or any(
                            not unchanged(info, os.stat(name, dir_fd=current, follow_symlinks=False))
                            for name, info in files.items())):
                        raise ValueError("publication changed")
        return checks
    except FileNotFoundError:
        if not opened:
            return {}
    except (OSError, ValueError, KeyError, TypeError, ArithmeticError, RuntimeError):
        pass
    return {key: False for key in checks.keys() | {k for k, _, _ in PUBLICATIONS}}


BOOK_ACTIONS = {"SHADOW": "OBSERVE", "COOLDOWN": "COOLDOWN", "DEMOTED": "DEMOTED_TO_SHADOW"}


def shadow_only(row):
    return (isinstance(row, dict) and row["tier3_locked"] is True
            and row["route"] == "ROUTE_SHADOW_ONLY" and row["qualification"] == "NOT_QUALIFIED")


CAPPED_NAMES = ("barbell.cappedcore.forward.json", "barbell.cappedcore.invvol.forward.json")
CAPPED_REPORT = "barbell.cappedcore.lifecycle.json"
GENERATION = ("as_of", "etf_tape_sha256", "crypto_tape_sha256")
HISTORY = ("bars_processed", "etf_bars_processed", "crypto_first_date", "etf_first_date")


def capped_receipt(raw, mode, unique, reference):
    """Bind the verified companion to the v1 inputs. Its ETF clamp can leave idle cash."""
    doc = json.loads(raw.decode("utf-8"), object_pairs_hook=unique)
    if (not isinstance(doc, dict) or doc["schema"] != "gelt.barbell.forward.v1"
            or doc["strategy"] != "barbell500-lowvol-capped-core-" + mode or doc["mode"] != mode
            or doc["tier3_locked"] is not True or doc["route"] != "ROUTE_SHADOW_ONLY"
            or doc["status"] != "NOT_QUALIFIED" or doc["reserve_cash"] != "50.00"
            or not isinstance(doc["drawdown_episodes"], list)
            or any(doc[key] != reference[key] for key in GENERATION + HISTORY)
            or not all(re.fullmatch(r"(?:0|[1-9][0-9]{0,2})[.][0-9]{2}", doc[k])
                       for k in ("etf_cap", "crypto_cap"))):
        raise ValueError("invalid companion receipt")
    etf, crypto = Fraction(doc["etf_cap"]), Fraction(doc["crypto_cap"])
    if (not 150 <= etf <= 225 or not 150 <= crypto <= 300
            or (mode == "fixed" or doc["state"] == "warmup") and (etf, crypto) != (225, 225)
            or etf + crypto != 450 and not (etf == 225 and crypto < 225)):
        raise ValueError("invalid companion caps")
    return doc


def verified_books(raw_report, receipts, now, unique, read):
    report = json.loads(raw_report.decode("utf-8"), object_pairs_hook=unique)
    if (not shadow_only(report) or report["schema"] != "gelt.barbell.lifecycle.v1"
            or report["as_of"] != now.date().isoformat() + "T00:00:00Z"
            or not isinstance(report["books"], list) or len(report["books"]) != 2):
        raise ValueError("invalid or stale lifecycle")
    docs = {}
    for mode, book, raw in zip(("fixed", "invvol"), report["books"], receipts, strict=True):
        docs[mode] = read(raw, mode)
        if (not shadow_only(book) or book["verified"] is not True or book["mode"] != mode
                or book["action"] != BOOK_ACTIONS[book["state"]] or not isinstance(book["transitions"], list)
                or book["receipt_sha256"] != hashlib.sha256(raw).hexdigest()
                or any(docs[mode][key] != report[key] for key in GENERATION)):
            raise ValueError("unmatched lifecycle book")
    return docs


def lifecycle(root, now, excluded, private_bundle, unique, names, barbell_document):
    """Legacy v1-only trees remain valid. Any companion artifact requires all six files."""
    try:
        folder = root / "barbell-lifecycle"
        forward = root / "barbell-forward"
        capped = private_bundle(folder, (CAPPED_REPORT,), 64 << 10, excluded)
        companion = bool(capped or private_bundle(forward, CAPPED_NAMES, 512 << 10, excluded))
        reports = ("barbell.lifecycle.json", CAPPED_REPORT) if companion else ("barbell.lifecycle.json",)
        rows = private_bundle(folder, reports, 64 << 10, excluded)
        if not rows:
            return {"barbell_lifecycle": False} if companion else {}
        receipts = private_bundle(forward, names + CAPPED_NAMES if companion else names, 512 << 10, excluded)
        docs = verified_books(rows[0], receipts[:2], now, unique, barbell_document)
        if companion:
            verified_books(rows[1], receipts[2:], now, unique,
                           lambda raw, mode: capped_receipt(raw, mode, unique, docs[mode]))
        return {"barbell_lifecycle": True}
    except (OSError, ValueError, KeyError, TypeError, RecursionError, OverflowError):
        return {"barbell_lifecycle": False}


def unchanged(before, after):
    return (os.path.samestat(before, after) and before.st_ctime_ns == after.st_ctime_ns
            and before.st_size == after.st_size)


def private_bytes(fd, name, info):
    with open(name, "rb", opener=lambda leaf, flags: os.open(
            leaf, flags | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=fd)) as f:
        if not unchanged(info, os.fstat(f.fileno())):
            raise ValueError("changed before open")
        raw = f.read(info.st_size + 1)
        if len(raw) != info.st_size or not unchanged(info, os.fstat(f.fileno())):
            raise ValueError("changed during read")
        return raw


def unique_fields(pairs):
    obj = dict(pairs)
    if len(obj) != len(pairs):
        raise ValueError("duplicate key")
    return obj


def decimal(token):
    if not re.fullmatch(r"-?(?:0|[1-9][0-9]{0,32})\.[0-9]{0,31}[1-9]", token):
        raise ValueError("invalid decimal")
    return Fraction(token)


def document(raw):
    return json.loads(raw.decode("utf-8"), object_pairs_hook=unique_fields,
                      parse_float=decimal, parse_constant=decimal)


def stamp(text):
    # Preserve all nine digits for ordering and the input commitment.
    match = re.fullmatch(r"([0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2})(?:\.([0-9]{0,8}[1-9]))?Z", text)
    if not match:
        raise ValueError("noncanonical observation")
    return (datetime.fromisoformat(match[1]).replace(tzinfo=timezone.utc),
            int((match[2] or "").ljust(9, "0")))


def observations(raw):
    seen, times = set(), set()
    for line in raw.decode("ascii").removesuffix("\n").split("\n"):
        digest, separator, at = line.partition(".json=")
        instant = stamp(at)
        if (not separator or not re.fullmatch("[0-9a-f]{64}", digest)
                or digest in seen or instant in times or len(seen) >= 256):
            raise ValueError("invalid observation mapping")
        seen.add(digest)
        times.add(instant)
        yield instant, digest, at


def latest_sessions(raw):
    latest = {}
    for instant, digest, at in observations(raw):
        day = instant[0].date()
        if day not in latest or instant > latest[day][0]:
            latest[day] = instant, digest, at
    return sorted(latest.values())


def ledger_now():
    return datetime.now(timezone.utc)


def expected_session(now):
    # Before the scheduled run the previous trading day is still current.
    due = now.date() - timedelta(days=int((now.hour, now.minute) < (21, 15)))
    while not session_day(due):
        due -= timedelta(days=1)
    return due


def ledger_check(root, fd, files, publication_directory, excluded):
    ledger = files["options.ledger.json"]
    now = ledger_now()
    if (ledger.st_mtime_ns < max(files["observed-at.txt"].st_mtime_ns, files["options.audit.json"].st_mtime_ns)
            or not 0 <= now.timestamp() - ledger.st_mtime <= 5 * 86400):
        return False
    selected = latest_sessions(private_bytes(fd, "observed-at.txt", files["observed-at.txt"]))
    raw = private_bytes(fd, "options.ledger.json", ledger)
    due = expected_session(now)
    if not raw.endswith(b"\n") or len(selected) < 2:
        return False
    last, nanos = selected[-1][0]
    if last.date() < due or int(last.timestamp()) * 10**9 + nanos > ledger.st_mtime_ns:
        return False
    doc = document(raw)
    tape = "".join(f"{digest}.json={at}\n" for _, digest, at in selected)
    if not ledger_header(doc, selected, hashlib.sha256(tape.encode()).hexdigest()):
        return False
    # Only named, digest-bound inputs. Never search for an alternative capture.
    if Path.home() not in root.parents or ".." in root.parts:
        return False
    with publication_directory(root / "options-snapshots") as captures:
        folder = os.fstat(captures)
        if folder.st_uid != os.geteuid() or folder.st_mode != stat.S_IFDIR | 0o700:
            return False
        valid = reconcile(doc, selected, captures, excluded)
        with publication_directory(root / "options-snapshots") as current:
            return valid and unchanged(folder, os.fstat(current))


LOCKS = dict(status="NOT_QUALIFIED", route="ROUTE_SHADOW_ONLY", options_live_unlock_usd="2500.00",
             live_allocated="0.00", feed="indicative", reconciliation_status="RECONCILED")
COUNTS = {"close_dte", "open_count", "closed_count", "flattened_at_dte_2_count", "unresolved_quote_holds"}
AMOUNTS = set("""fee_per_leg_contract initial_cash_usd cash_usd open_risk_usd exit_reserve_usd fees_usd
realized_usd unrealized_usd equity_usd entry_debit_usd crossing_drag_usd""".split())
EVENT_NUMBERS = {"long_price", "short_price", "realized_usd", "unrealized_usd", "crossing_drag_usd"}
ROOTS = {"SPY", "QQQ", "IBIT"}


def ledger_header(doc, selected, digest):
    expected = LOCKS.keys() | COUNTS | AMOUNTS | {"tier3_locked", "input_sha256", "sessions", "crossing_drag_bps"}
    if not isinstance(doc, dict):
        return False
    if doc.get("skipped_roots"):
        expected.add("skipped_roots")
    return (doc.keys() == expected and doc["tier3_locked"] is True
            and all(doc[k] == v for k, v in LOCKS.items()) and doc["input_sha256"] == digest
            and all(type(doc[k]) is int for k in COUNTS) and doc["close_dte"] == 2
            and all(type(doc[k]) in (int, Fraction) for k in AMOUNTS)
            and doc["initial_cash_usd"] == 500 and doc["fee_per_leg_contract"] == Fraction("0.655")
            and doc["unresolved_quote_holds"] == 0 and isinstance(doc["sessions"], list)
            and len(doc["sessions"]) == len(selected))


def quotes(fd, digest, instant, remaining, excluded):
    name = digest + ".json"
    info = os.stat(name, dir_fd=fd, follow_symlinks=False)
    if (info.st_mode != stat.S_IFREG | 0o600 or info.st_uid != os.geteuid()
            or info.st_nlink != 1 or not 0 < info.st_size <= min(8 << 20, remaining)
            or excluded is not None and os.path.samestat(info, excluded)):
        raise ValueError("unsafe snapshot")
    raw = private_bytes(fd, name, info)
    if hashlib.sha256(raw).hexdigest() != digest:
        raise ValueError("snapshot digest mismatch")
    record = document(raw)
    if (record["utc_date"] != instant[0].date().isoformat() or record["feed"] != "indicative"
            or not isinstance(record["quotes"], list)):
        raise ValueError("wrong capture")
    rows = unique_fields([(q["symbol"], q) for q in record["quotes"]])
    return rows, remaining - len(raw), info


def market(row, instant):
    at, nanos = stamp(row["timestamp"])
    age = (instant[0] - at).total_seconds() * 10**9 + instant[1] - nanos
    if (not 0 <= age <= 900 * 10**9 or at.date() != instant[0].date()
            or not all(re.fullmatch(r"[0-9]{1,16}(?:\.[0-9]{1,16})?", row[k]) for k in ("bid", "ask"))):
        raise ValueError("invalid held quote")
    bid, ask = Fraction(row["bid"]), Fraction(row["ask"])
    if not 0 < bid <= ask:
        raise ValueError("invalid spread")
    return bid, ask


# Same pinned NYSE days as healthcheck.CLOSED. Never extrapolate.
CLOSED = frozenset("""
2025-01-01 2025-01-09 2025-01-20 2025-02-17 2025-04-18 2025-05-26 2025-06-19 2025-07-04
2025-09-01 2025-11-27 2025-12-25 2026-01-01 2026-01-19 2026-02-16 2026-04-03 2026-05-25
2026-06-19 2026-07-03 2026-09-07 2026-11-26 2026-12-25 2027-01-01 2027-01-18 2027-02-15
2027-03-26 2027-05-31 2027-06-18 2027-07-05 2027-09-06 2027-11-25 2027-12-24
""".split())


def session_day(day):
    if not 2025 <= day.year <= 2027:
        raise ValueError("outside calendar")
    return day.weekday() < 5 and day.isoformat() not in CLOSED


def spread(event, day):
    root = event["root"]
    pattern = r"(SPY|QQQ|IBIT)([0-9]{6})([CP])([0-9]{8})"
    long, short = (re.fullmatch(pattern, event[k]) for k in ("long", "short"))
    if (not long or not short or long.groups()[:3] != short.groups()[:3] or long[1] != root
            or min(int(long[4]), int(short[4])) <= 0
            or (long[4] < short[4]) != (long[3] == "C")
            or abs(int(long[4]) - 101000) >= abs(int(short[4]) - 101000)):
        raise ValueError("invalid legs")
    expiry = date.fromisoformat("20" + long[2])
    if type(event["dte"]) is not int or event["dte"] != (expiry - day).days or not 2 <= event["dte"] <= 45:
        raise ValueError("invalid DTE")
    deadline = expiry - timedelta(days=2)
    while not session_day(deadline):
        deadline -= timedelta(days=1)
    if (event["action"] == "CLOSE") != (day == deadline) or day > deadline:
        raise ValueError("incorrect close session")
    return Fraction(abs(int(long[4]) - int(short[4])), 1000)


def reconcile(doc, selected, captures, excluded):
    # Reprice only the reported legs. A mark never pays a fee or incurs crossing drag.
    held, inputs, remaining = {}, {}, 128 << 20
    fee = 2 * doc["fee_per_leg_contract"]
    debit = drag = closed = flattened = realized = 0
    expected_day = None
    for i, (session, (instant, digest, at)) in enumerate(zip(doc["sessions"], selected)):
        day = instant[0].date()
        if (not isinstance(session, dict) or session.keys() != {"at", "snapshot_sha256", "events"}
                or session["at"] != at or session["snapshot_sha256"] != digest
                or not session_day(day) or expected_day and day != expected_day):
            return False
        if i + 1 < len(selected):
            expected_day = day + timedelta(days=1)
            while not session_day(expected_day):
                expected_day += timedelta(days=1)
        rows, remaining, inputs[digest] = quotes(captures, digest, instant, remaining, excluded)
        events = session["events"]
        if not isinstance(events, list) or len(events) > 3:
            return False
        roots = [e["root"] for e in events]
        if i == 0:
            if (not roots or roots != sorted(set(roots))
                    or doc.get("skipped_roots", []) != sorted(ROOTS.difference(roots))):
                return False
            opened = len(roots)
        elif sorted(roots) != sorted(held):
            return False
        unrealized = 0
        for e in events:
            if (not isinstance(e, dict) or e.keys() != EVENT_NUMBERS | {"root", "long", "short", "dte", "action"}
                    or not all(type(e[k]) in (int, Fraction) for k in EVENT_NUMBERS)):
                return False
            width = spread(e, day)
            root, long, short = e["root"], e["long"], e["short"]
            lb, la = market(rows[long], instant)
            sb, sa = market(rows[short], instant)
            mark = (lb - sa) * 100
            if mark > width * 100:
                return False
            if i == 0:
                basis = (la - sb) * 100
                if e["action"] != "OPEN" or e["dte"] < 14 or not 0 < basis < width * 100:
                    return False
                held[root] = long, short, basis
                debit += basis
                realized -= fee
            elif (long, short) != held[root][:2] or e["action"] not in ("CLOSE", "MARK"):
                return False
            prices = (la, sb) if i == 0 else (lb, sa)
            cost = 0 if e["action"] == "MARK" else (la - lb + sa - sb) * 50
            drag += cost
            pnl, floating = -fee, mark - held[root][2]
            if e["action"] == "CLOSE":
                del held[root]
                closed += 1
                flattened += int(e["dte"] == 2)
                realized += floating - fee
                pnl, floating = floating - 2 * fee, 0
            if ((e["long_price"], e["short_price"]) != prices or e["crossing_drag_usd"] != cost
                    or e["realized_usd"] != pnl or e["unrealized_usd"] != floating):
                return False
            unrealized += floating
    for digest, info in inputs.items():
        if not unchanged(info, os.stat(digest + ".json", dir_fd=captures, follow_symlinks=False)):
            return False
    basis = sum(p[2] for p in held.values())
    reserve = len(held) * fee
    bps = drag * 10000 / debit
    encoded = doc["crossing_drag_bps"]
    if type(encoded) is str:
        denominator = bps.denominator
        for factor in (2, 5):
            while denominator % factor == 0:
                denominator //= factor
        if denominator == 1 or encoded != str(bps):
            return False
    elif type(encoded) not in (int, Fraction) or encoded != bps:
        return False
    return (debit + 2 * opened * fee <= 250 and doc["entry_debit_usd"] == debit
            and doc["open_count"] == len(held) and doc["closed_count"] == closed
            and doc["flattened_at_dte_2_count"] == flattened and doc["crossing_drag_usd"] == drag
            and doc["cash_usd"] == 500 + realized - basis >= reserve and doc["exit_reserve_usd"] == reserve
            and doc["open_risk_usd"] == basis + 2 * reserve and doc["fees_usd"] == fee * (opened + closed)
            and doc["realized_usd"] == realized and doc["unrealized_usd"] == unrealized
            and doc["equity_usd"] == 500 + realized + unrealized)


def calibration_document(raw, *, companion=False):
    # An exact percentile may have many more places than a quote or fee.
    def number(token):
        if not re.fullmatch(r"-?(?:0|[1-9][0-9]{0,32})\.[0-9]{0,255}[1-9]", token):
            raise ValueError("invalid calibration number")
        return Fraction(token)

    def integer(token):
        if token == "-0":
            raise ValueError("negative zero")
        return int(token)

    if not raw.endswith(b"\n"):
        raise ValueError("truncated publication")
    return json.loads(raw.decode("utf-8"), object_pairs_hook=unique_fields,
                      parse_int=integer if companion else int, parse_float=number, parse_constant=number)


def calibration_check(root, fd, files, publication_directory, excluded):
    """Reprice only an explicitly published companion and its digest-bound fixtures."""
    def read(name):
        return private_bytes(fd, name, files[name])

    if Path.home() not in root.parents or ".." in root.parts:
        return False
    return bool(calibration_summary(root, read("options.audit.json"), read("observed-at.txt"),
                                    read(CALIBRATION[1]), publication_directory, ledger_now(), excluded))


def calibration_summary(root, audit, clock, raw, publication_directory, now, excluded=None):
    """Validate against the caller's private, pinned audit generation and explicit clock."""
    original = calibration_document(audit)
    doc = calibration_document(raw, companion=True)
    ordered = sorted(observations(clock))
    last = ordered[-1][0]
    if (not session_day(last[0].date()) or last[0].date() < expected_session(now)
            or last > (now.replace(microsecond=0), now.microsecond * 1000)):
        return False
    tape = "".join(f"{digest}.json={at}\n" for _, digest, at in ordered)
    header = dict(route="ROUTE_SHADOW_ONLY", qualification="NOT_QUALIFIED", tier3_locked=True,
                  options_live_unlock_usd="2500.00", feed="indicative", disclaimer="Indicative != OPRA",
                  close_dte=doc["close_dte"], contract_terms_status=doc["contract_terms_status"])
    if (not shadow_only(doc) or not shadow_only(original)
            or type(doc["close_dte"]) is not int or not 2 <= doc["close_dte"] < 45
            or doc["contract_terms_status"] not in ("UNVERIFIED_CONTRACT_TERMS", "VERIFIED_STANDARD_CONTRACTS")
            or any(doc[k] != v or original[k] != v for k, v in header.items())
            or not isinstance(original["roots"], dict) or original["roots"].keys() != ROOTS
            or type(original["aggregate"]["captures"]) is not int or original["aggregate"]["captures"] != len(ordered)
            or doc.keys() != header.keys() | {"roots", "schema", "input_sha256", "audit_sha256"}
            or doc["schema"] != "gelt.options.calibration.v1"
            or doc["audit_sha256"] != hashlib.sha256(audit).hexdigest()
            or doc["input_sha256"] != hashlib.sha256(tape.encode()).hexdigest()
            or not isinstance(doc["roots"], dict) or doc["roots"].keys() != ROOTS):
        return False
    stats = {r: dict(samples=0, rejected_zero_bid=0, rejected_wide_spread=0,
                     min_underlying_move_usd=None, natural_debit_usd=None, natural_close_usd=None)
             for r in ROOTS}
    widths = {r: [] for r in ROOTS}
    remaining, inputs = 128 << 20, {}
    with publication_directory(root / "options-snapshots") as captures:
        folder = os.fstat(captures)
        if folder.st_uid != os.geteuid() or folder.st_mode != stat.S_IFDIR | 0o700:
            return False
        for instant, digest, _ in ordered:
            rows, remaining, inputs[digest] = quotes(captures, digest, instant, remaining, excluded)
            calibrate_capture(rows, instant, doc["close_dte"], stats, widths)
        for digest, info in inputs.items():
            if not unchanged(info, os.stat(digest + ".json", dir_fd=captures, follow_symlinks=False)):
                return False
        with publication_directory(root / "options-snapshots") as current:
            if not unchanged(folder, os.fstat(current)):
                return False
    for name, values in widths.items():
        values.sort()
        n = len(values)
        row = stats[name]
        row["samples"] = n
        row["median_spread_drag_bps"] = (values[(n-1)//2] + values[n//2])/2 if n else None
        row["p90_spread_drag_bps"] = values[(9*n-1)//10] if n else None
        for key, value in row.items():
            if isinstance(value, Fraction):
                denominator = value.denominator
                for prime in (2, 5):
                    while denominator % prime == 0:
                        denominator //= prime
                if denominator != 1:
                    row[key] = str(value)
                elif value.denominator == 1:
                    row[key] = int(value)
        actual = doc["roots"][name]
        if actual != row or any(type(actual[k]) is not type(v) for k, v in row.items()):
            return False
        # A natural close can be negative in the producer. The health
        # readout accepts only nonnegative diagnostics.
        if row["natural_close_usd"] is not None and row["natural_close_usd"] < 0:
            return False
    # Keep terminating decimals exact on the morning JSON wire too.
    return dict(sha256=hashlib.sha256(raw).hexdigest(), last_session=last[0].date().isoformat(),
                contract_terms_status=doc["contract_terms_status"], roots=json.loads(raw, parse_float=str)["roots"])


def calibrate_capture(rows, instant, close_dte, stats, widths):
    chains = {}
    # Snapshot prices carry at most 16 decimal places. Scale exactly once
    # per leg to keep Fraction arithmetic out of the all-strikes scan.
    scale = 10**16
    day = instant[0].date()
    if not 2 <= len(rows) <= 15064 or list(rows) != sorted(rows):
        raise ValueError("bad chain")
    for symbol, row in rows.items():
        m = re.fullmatch(r"(SPY|QQQ|IBIT)([0-9]{6})([CP])([0-9]{8})", symbol)
        at, nanos = stamp(row["timestamp"])
        if (not m or not int(m[4]) or (at, nanos) > instant
                or not all(re.fullmatch(r"(?:0|[1-9][0-9]{0,15})(?:\.[0-9]{1,16})?", row[k]) for k in ("bid", "ask"))):
            raise ValueError("invalid calibration quote")
        dte = (date.fromisoformat("20"+m[2]) - day).days
        if not 1 <= dte <= 45:
            raise ValueError("invalid expiry")
        if at.date() != day or (at + timedelta(minutes=15), nanos) < instant:
            raise ValueError("stale calibration quote")
        if dte < 14 or dte <= close_dte:
            continue
        root = m[1]
        bid, ask = Fraction(row["bid"]), Fraction(row["ask"])
        if bid == 0:
            stats[root]["rejected_zero_bid"] += 1
            continue
        if ask < bid:
            continue
        width = ask - bid
        widths[root].append(10000 * width / ask)
        if width > Fraction(1, 2) or 4 * width > ask:
            stats[root]["rejected_wide_spread"] += 1
            continue
        leg = (int(m[4]) * (scale // 1000), int(bid * scale), int(ask * scale))
        chains.setdefault((root, dte, m[3]), []).append(leg)
    for (root, _, right), legs in chains.items():
        if right == "P":
            legs.reverse()
        result = stats[root]
        minimum = result["min_underlying_move_usd"]
        best = scale + 1 if minimum is None else int(minimum * scale)
        for i, (strike, bid, ask) in enumerate(legs):
            if ask - bid >= best:
                continue
            for j in range(i+1, len(legs)):
                other, wing_bid, wing_ask = legs[j]
                debit = ask - wing_bid
                if not 0 < debit <= 5 * scale // 2 or debit >= abs(strike-other):
                    continue
                credit = bid - wing_ask
                if debit - credit < best:
                    best = debit - credit
                    result.update(min_underlying_move_usd=Fraction(best, scale),
                                  natural_debit_usd=Fraction(debit, scale), natural_close_usd=Fraction(credit, scale))
