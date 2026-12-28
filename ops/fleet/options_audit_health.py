"""Offline options audit, barbell lifecycle and Cobalt contracts for healthcheck.py."""
from fractions import Fraction
import hashlib
import json
import os
import stat
import re


UNITS = {
    "gelt-barbell-lifecycle.service": "b83b0a462589c8366e467acd2ded81479f0c19155edb888ec27d595f5566ec1c",
    "gelt-barbell-lifecycle.timer": "528ee3946ae896f8be46e1d6bfaf34240308fb41eff1db5c4a515c9c5b45f941",
    "gelt-options-snapshot.service": "1d8eff263be5d2093e365453e8a9412c3c1c505d7cff6d551cac77c529455e03",
    "gelt-options-audit.service": "8d420bb02c00e785c6cbba6fbba55a12cbda573f925ea47d47f88096fa5ae5a6",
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
                ("options_observed_at", "observed-at.txt", 32 << 10))


def check(root, publication_directory, excluded=None):
    """Check optional metadata only. The collector may precede the first audit."""
    checks = {}
    opened = False
    try:
        with publication_directory(root / "options-audit") as fd:
            opened = True
            folder = os.fstat(fd)
            if folder.st_mode != stat.S_IFDIR | 0o700 or folder.st_uid != os.geteuid():
                raise ValueError("unsafe audit directory")
            for key, name, limit in PUBLICATIONS:
                try:
                    info = os.stat(name, dir_fd=fd, follow_symlinks=False)
                except FileNotFoundError:
                    continue
                checks[key] = (info.st_mode == stat.S_IFREG | 0o600 and info.st_uid == os.geteuid()
                               and info.st_nlink == 1 and 0 < info.st_size <= limit
                               and (excluded is None or not os.path.samestat(info, excluded)))
        return checks
    except FileNotFoundError:
        if not opened:
            return {}
    except (OSError, ValueError):
        pass
    return {key: False for key, _, _ in PUBLICATIONS}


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
