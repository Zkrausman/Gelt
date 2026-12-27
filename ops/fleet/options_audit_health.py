"""Offline options audit, barbell lifecycle and Cobalt contracts for healthcheck.py."""
import hashlib
import json
import os
import stat


UNITS = {
    "gelt-barbell-lifecycle.service": "7feb20b59dfdedea09b63ab3a6c83f6a6821bcc255b743cd3dc412cc56509341",
    "gelt-barbell-lifecycle.timer": "e7ab53b45e382c2497ae8562b18834a91db90b78f2b38268e8a9af8105d9edb5",
    "gelt-options-snapshot.service": "1d8eff263be5d2093e365453e8a9412c3c1c505d7cff6d551cac77c529455e03",
    "gelt-options-audit.service": "8d420bb02c00e785c6cbba6fbba55a12cbda573f925ea47d47f88096fa5ae5a6",
    "gelt-options-audit.timer": "5e113098a67e47b796d51b2a6f085659dc76f3026906d6f12e101f113bd8a95a",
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


def lifecycle(root, now, excluded, private_bundle, unique, names, barbell_document):
    """Bind optional daily metadata to the two scheduled LowVol receipts, even after a pointer refresh."""
    try:
        rows = private_bundle(root / "barbell-lifecycle", ("barbell.lifecycle.json",), 64 << 10, excluded)
        if not rows:
            return {}
        report = json.loads(rows[0].decode("utf-8"), object_pairs_hook=unique)
        if (not shadow_only(report) or report["schema"] != "gelt.barbell.lifecycle.v1"
                or report["as_of"] != now.date().isoformat() + "T00:00:00Z"
                or not isinstance(report["books"], list) or len(report["books"]) != 2):
            raise ValueError("invalid or stale lifecycle")
        receipts = private_bundle(root / "barbell-forward", names, 512 << 10, excluded)
        for mode, book, raw in zip(("fixed", "invvol"), report["books"], receipts, strict=True):
            receipt = barbell_document(raw, mode)
            if (not shadow_only(book) or book["verified"] is not True or book["mode"] != mode
                    or book["action"] != BOOK_ACTIONS[book["state"]] or not isinstance(book["transitions"], list)
                    or book["receipt_sha256"] != hashlib.sha256(raw).hexdigest()
                    or any(receipt[key] != report[key] for key in ("as_of", "etf_tape_sha256", "crypto_tape_sha256"))):
                raise ValueError("unmatched lifecycle book")
        return {"barbell_lifecycle": True}
    except (OSError, ValueError, KeyError, TypeError, RecursionError, OverflowError):
        return {"barbell_lifecycle": False}
