"""Offline New Year rehearsal using the fleet's publication clocks and invented inputs."""
from datetime import date, datetime, timedelta, timezone
import hashlib
import importlib.util
import json
from pathlib import Path
import sys
import tempfile

if __package__:
    from . import healthcheck as health
else:
    # Also support python3 -IS without adding the working directory to sys.path.
    sys.dont_write_bytecode = True
    spec = importlib.util.spec_from_file_location("healthcheck", Path(__file__).with_name("healthcheck.py"))
    health = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(health)


LAST = date(2026, 12, 31)
REOPEN = date(2027, 1, 4)
BOOKS = ("btc-short-window", "eth-short-window")


def encoded(doc):
    return json.dumps(doc, separators=(",", ":")).encode()


def publish_etf(path, day):
    books = [dict(sleeve=cap, bps=fee, equity=cap, spy_equity=cap, held="", target="", latest_decision=None)
             for cap in (225, 450) for fee in (5, 10, 15)]
    path.write_bytes(encoded(dict(schema="gelt.etf.forward.v1", tier3_locked=True, route="ROUTE_SHADOW_ONLY",
                                  calendar="NYSE-2025-2027-v1", tape_sha256="a"*64,
                                  as_of=f"{day}T22:05:00Z", books=books)))
    path.chmod(0o600)


def publish_options(root, day):
    """One indicative quote per root. Bind the observation clock and calibration to the capture."""
    folder = root/"options-snapshots"
    folder.mkdir(mode=0o700, exist_ok=True)
    roots = ("IBIT", "QQQ", "SPY")
    quotes = [dict(symbol=name+"270122C00100000", bid="1.90", ask="2", timestamp=f"{day}T20:45:00Z")
              for name in roots]
    capture = encoded(dict(utc_date=str(day), feed="indicative", quotes=quotes))
    name = hashlib.sha256(capture).hexdigest()+".json"
    (folder/name).write_bytes(capture)
    (folder/name).chmod(0o600)
    clock = f"{name}={day}T20:45:01Z\n".encode()
    header = dict(tier3_locked=True, route="ROUTE_SHADOW_ONLY", qualification="NOT_QUALIFIED",
                  feed="indicative", disclaimer="Indicative != OPRA", close_dte=2,
                  contract_terms_status="UNVERIFIED_CONTRACT_TERMS", options_live_unlock_usd="2500.00")
    audit = encoded(dict(header, roots={k: {} for k in roots}, aggregate=dict(captures=1)))+b"\n"
    stats = dict(samples=1, rejected_zero_bid=0, rejected_wide_spread=0, median_spread_drag_bps=500,
                 p90_spread_drag_bps=500, min_underlying_move_usd=None, natural_debit_usd=None, natural_close_usd=None)
    calibration = encoded(dict(header, schema="gelt.options.calibration.v1", roots=dict.fromkeys(roots, stats),
                               input_sha256=hashlib.sha256(clock).hexdigest(),
                               audit_sha256=hashlib.sha256(audit).hexdigest()))+b"\n"
    return audit, clock, calibration


def receipts(day):
    return [dict(strategy_id=book, ts_utc=f"{day}T00:00:00Z", from_stage="shadow_active", to_stage="shadow_active")
            for book in BOOKS]


def clocks(root, options, daily, now):
    return dict(etf=health.etf_clock(root/"etf.forward.json", now, None),
                options=bool(health.audit.calibration_summary(root, *options, health.publication_directory, now)),
                crypto=health.current_receipts(daily, set(BOOKS), f"{now.date()}T00:00:00Z"))


def replay():
    """Withhold Monday publications through both deadlines, then restore each independently."""
    with tempfile.TemporaryDirectory() as directory:
        root = Path(directory).resolve()
        path = root/"etf.forward.json"
        publish_etf(path, LAST)
        options = publish_options(root, LAST)
        rows = []

        def check(now, etf="current", calibrated=True):
            got = clocks(root, options, receipts(now.date()), now)
            if got != dict(etf=etf, options=calibrated, crypto=True):
                raise ValueError(f"unexpected fleet clocks at {now.isoformat()} {got}")
            rows.append(dict(at=now.isoformat(), **got))

        for offset in range(4):
            check(datetime(2026, 12, 31, 22, 5, tzinfo=timezone.utc)+timedelta(days=offset))
        opened = datetime(2027, 1, 4, 14, 30, tzinfo=timezone.utc)
        audit_due = opened.replace(hour=21, minute=15)
        etf_due = opened.replace(hour=22, minute=5)
        tick = timedelta(microseconds=1)
        check(opened)
        check(opened.replace(hour=21, minute=0))
        check(audit_due-tick)
        check(audit_due, calibrated=False)
        check(etf_due-tick, calibrated=False)
        check(etf_due, etf="stale", calibrated=False)
        options = publish_options(root, REOPEN)
        check(etf_due, etf="stale")
        publish_etf(path, REOPEN)
        check(etf_due)
        return dict(synthetic=True, tier3_locked=True, route="ROUTE_SHADOW_ONLY", checks=rows)


if __name__ == "__main__":
    print(json.dumps(replay(), sort_keys=True))
