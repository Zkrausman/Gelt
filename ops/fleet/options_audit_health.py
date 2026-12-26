"""Offline options audit and Cobalt template contracts for healthcheck.py."""
import os
import stat


UNITS = {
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
