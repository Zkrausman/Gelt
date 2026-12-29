"""Read-only Linux gate for the offline Barbell Paper planning package."""

from contextlib import contextmanager
from datetime import datetime, timezone
from decimal import Decimal, Inexact, localcontext
import hashlib
import json
import os
import re
import stat
import sys


ORIGIN = "https://paper-api.alpaca.markets"
FLOOR = "0.000207247"
ETF = {"GLD", "QQQ", "SMH", "TLT", "XLE"}
CRYPTO = {"BTC/USD", "ETH/USD"}
STATE = {"paper.env", "manifest.json", "receipt.json", "snapshot.json"}
EVIDENCE = {"journal", "journal.json", "drift.json"}
BUDGET = "sleeve-budget.json"
MARKER = "OWNER_APPROVED"
CAPPED = "barbell500-lowvol-capped-core-invvol"
FETCH = {"paper.env", "manifest.json", MARKER}
DIRECTORY = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW


class Refusal(Exception):
    """Only fixed codes can reach stdout."""


def check(ok, code="INVALID_INPUT"):
    if not ok:
        raise Refusal(code)


def identity(info):
    return info.st_dev, info.st_ino, info.st_ctime_ns, info.st_mtime_ns


def private(info, directory=False):
    mode = stat.S_IFDIR | 0o700 if directory else stat.S_IFREG | 0o600
    check(info.st_uid == os.geteuid() and info.st_mode == mode
          and (directory or info.st_nlink == 1), "UNSAFE_PATH")


@contextmanager
def root(path):
    parts = path.split("/")
    check(parts[0] == "" and all(p not in ("", ".", "..", ".git", "gelt-datalake")
          and "holdout" not in p.lower() for p in parts[1:]), "UNSAFE_PATH")
    fd = os.open("/", DIRECTORY)
    try:
        for part in parts[1:]:
            info = os.fstat(fd)
            check(info.st_uid in (0, os.geteuid()) and
                  (not info.st_mode & 0o022 or info.st_mode & stat.S_ISVTX), "UNSAFE_PATH")
            child = os.open(part, DIRECTORY, dir_fd=fd)
            os.close(fd)
            fd = child
        private(os.fstat(fd), True)
        yield fd
    finally:
        os.close(fd)


def names(fd, limit):
    result = set()
    with os.scandir(fd) as entries:
        for entry in entries:
            check(len(result) < limit)
            result.add(entry.name)
    return result


def inventory(fd, fetch=False):
    files = names(fd, 10)
    if fetch:
        check(MARKER in files, "APPROVAL_REQUIRED")
        check(files in (FETCH, FETCH | {"snapshot.json"}), "INVENTORY")
    else:
        check(files - {MARKER, "quotes.json", BUDGET} in (STATE, STATE | EVIDENCE), "INVENTORY")
    result = {}
    for name in files:
        info = os.stat(name, dir_fd=fd, follow_symlinks=False)
        private(info, name == "journal")
        result[name] = identity(info)
    if "journal" in files:
        journal = os.open("journal", DIRECTORY, dir_fd=fd)
        try:
            private(os.fstat(journal), True)
            for name in names(journal, 32):
                info = os.stat(name, dir_fd=journal, follow_symlinks=False)
                private(info)
                result["journal/" + name] = identity(info)
        finally:
            os.close(journal)
    return result


def read(fd, name, limit=4 << 20):
    before = os.stat(name, dir_fd=fd, follow_symlinks=False)
    private(before)
    check(0 < before.st_size <= limit)
    with os.fdopen(os.open(name, os.O_RDONLY | os.O_NONBLOCK | os.O_NOFOLLOW, dir_fd=fd), "rb") as f:
        check(identity(before) == identity(os.fstat(f.fileno())))
        data = f.read(limit + 1)
        check(len(data) == before.st_size and identity(before) == identity(os.fstat(f.fileno())))
    return data


def digest(raw):
    return hashlib.sha256(raw).hexdigest()


def unique(pairs):
    obj = dict(pairs)
    check(len(obj) == len(pairs))
    return obj


def decode(raw):
    obj = json.loads(raw.decode("utf-8"), object_pairs_hook=unique,
                     parse_constant=lambda _: check(False), parse_float=lambda _: check(False))
    check(type(obj) is dict)
    return obj


def timestamp(value):
    check(re.fullmatch(r"[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z", value))
    return int(datetime.strptime(value, "%Y-%m-%dT%H:%M:%SZ").replace(tzinfo=timezone.utc).timestamp())


def amount(value, scale=2):
    check(re.fullmatch(r"(?:0|[1-9][0-9]{0,11})\.[0-9]{%d}" % scale, value))
    return Decimal(value)


def position_amount(value):
    """Exact balance, including post-fee dust. Never use for an order or price."""
    check(type(value) is str and re.fullmatch(r"(?:0|[1-9][0-9]{0,11})\.[0-9]{1,18}", value))
    return Decimal(value)


@contextmanager
def position_arithmetic():
    # A balance times a mark can have 27 fractional places. Reject any
    # oversized product that cannot be represented exactly at precision 50.
    with localcontext() as ctx:
        ctx.prec = 50
        ctx.traps[Inexact] = True
        try:
            yield
        except Inexact:
            raise Refusal("INVALID_INPUT") from None


def locked(obj):
    check(obj["tier3_locked"] is True and obj["route"] == "ROUTE_SHADOW_ONLY", "LOCK_OR_ROUTE")


def planner_inputs(receipt, snapshot, now):
    locked(receipt)
    check(receipt["schema"] == "gelt.barbell.forward.v1" and
          receipt["strategy"] in ("barbell500-volcap-lowvol-invvol", CAPPED) and
          receipt["mode"] == "invvol" and receipt["status"] == "NOT_QUALIFIED")
    check(receipt["state"] == "active" and type(receipt["breaker_trips"]) is int and
          receipt["breaker_trips"] == 0 and amount(receipt["equity"]) > 425 and
          amount(snapshot["equity"]) > 425, "BREAKER")
    check(amount(receipt["reserve_cash"]) == 50
          and re.fullmatch(r"(?:0|[1-9][0-9]{0,11})\.[0-9]{2,18}", snapshot["free_cash"])
          and Decimal(snapshot["free_cash"]) >= 50, "RESERVE")
    bar, at = timestamp(receipt["as_of"]), timestamp(snapshot["at"])
    check(bar % 86400 == 0 and bar <= at < bar + 86400 and 0 <= now - at <= 300, "STALE_SNAPSHOT")
    check(set(snapshot) in ({"at", "equity", "free_cash", "positions"},
                            {"at", "equity", "free_cash", "positions", "pending_buys"}))
    check(type(snapshot["positions"]) is list)
    seen = set()
    for row in snapshot["positions"]:
        check(set(row) == {"symbol", "qty", "available", "price"})
        symbol = row["symbol"]
        check(symbol in ETF | CRYPTO and symbol not in seen and amount(row["price"], 9) > 0)
        seen.add(symbol)
        qty, available = position_amount(row["qty"]), position_amount(row["available"])
        # Go's positionAmount keeps at least nine places on snapshot wires.
        check(qty.as_tuple().exponent <= -9 and available.as_tuple().exponent <= -9 and available <= qty)
    pending = snapshot.get("pending_buys", [])
    check(type(pending) is list and set(pending) <= ETF | CRYPTO and len(set(pending)) == len(pending))
    # No alternate endpoint fields, including inside opaque episode metadata.
    fields = {"schema", "crypto_tape_sha256", "etf_tape_sha256", "strategy", "mode", "state",
              "as_of", "tier3_locked", "route", "status", "equity", "reserve_cash", "etf_cap",
              "crypto_cap", "max_dd_pct", "breaker_trips", "etf_held", "crypto_held",
              "bars_processed", "etf_bars_processed", "crypto_first_date", "etf_first_date"}
    check(set(receipt) in (fields, fields | {"drawdown_episodes"}))
    check(receipt["etf_held"] in ETF | {""} and receipt["crypto_held"] in CRYPTO | {""})
    for key in ("crypto_tape_sha256", "etf_tape_sha256"):
        check(re.fullmatch("[0-9a-f]{64}", receipt[key]))
    for key in ("bars_processed", "etf_bars_processed"):
        check(type(receipt[key]) is int and 1 <= receipt[key] <= 3650)
    check(timestamp(receipt["crypto_first_date"]) == bar - receipt["bars_processed"] * 86400)
    first = timestamp(receipt["etf_first_date"])
    check(first % 86400 == 0 and first <= bar - receipt["etf_bars_processed"] * 86400)
    a, b = amount(receipt["etf_cap"]), amount(receipt["crypto_cap"])
    check(min(a, b) >= 150 and amount(receipt["max_dd_pct"], 6) <= 100)
    check(a <= 225 and a + b <= 450 if receipt["strategy"] == CAPPED else a + b == 450)
    episodes = receipt.get("drawdown_episodes", [])
    check(type(episodes) is list and "://" not in json.dumps(episodes))


def ledger_amount(value, signed=False):
    check(re.fullmatch(r"-?(?:0|[1-9][0-9]{0,11})\.[0-9]{2,18}", value), "SLEEVE_BUDGET")
    result = Decimal(value)
    check(not result.is_signed() or signed and result != 0, "SLEEVE_BUDGET")
    return result


def sleeve_cash(fd, snapshot, expected):
    """Reconcile the net strategy book at the frozen account marks."""
    raw = read(fd, BUDGET)
    check(digest(raw) == expected, "SLEEVE_HASH")
    ledger = decode(raw)
    fields = ["realized_pnl_usd", "fees_paid_usd", "positions"]
    # Go accepts insignificant whitespace but requires canonical string tokens.
    check(b"\\" not in raw and list(ledger) in (fields, ["initial_usd", *fields])
          and type(ledger["positions"]) is list, "SLEEVE_BUDGET")
    initial = amount(ledger.get("initial_usd", "500.00"))
    check(0 < initial <= 500, "SLEEVE_BUDGET")
    with position_arithmetic():
        cash = (initial + ledger_amount(ledger["realized_pnl_usd"], signed=True)
                - ledger_amount(ledger["fees_paid_usd"]))
        book = {}
        for row in snapshot["positions"]:
            symbol = row["symbol"]
            units = position_amount(row["qty"])
            if symbol == "BTC/USD":
                units -= Decimal(FLOOR)
                check(units >= 0, "OWNER_FLOOR")
            if units:
                book[symbol] = (units, amount(row["price"], 9))
        market = Decimal(0)
        for row in ledger["positions"]:
            check(type(row) is dict and list(row) == ["symbol", "qty", "cost_basis_usd"]
                  and row["symbol"] in book, "SLEEVE_INVENTORY")
            units, price = book.pop(row["symbol"])
            check(position_amount(row["qty"]) == units, "SLEEVE_INVENTORY")
            basis = ledger_amount(row["cost_basis_usd"])
            check(basis > 0, "SLEEVE_BUDGET")
            cash -= basis
            market += units * price
        check(not book, "SLEEVE_INVENTORY")
        check(cash >= 50, "RESERVE")
        check(425 < cash + market < 10**12, "BREAKER")
        return cash


def inspect(fd, files, now, require_approval, fetch=False):
    manifest = read(fd, "manifest.json", 4096)
    m = decode(manifest)
    locked(m)
    check(m["origin"] == ORIGIN, "PAPER_ONLY")
    check(m.get("OwnerBTCFloor") == FLOOR, "OWNER_FLOOR")
    check(not require_approval or MARKER in files, "APPROVAL_REQUIRED")
    if MARKER in files:
        marker = decode(read(fd, MARKER, 1024))
        check(set(marker) == {"packet", "manifest_sha256", "approved_at", "expires_at"} and
              marker["packet"] == "SUPERVISED_PAPER_SOAK_2" and
              marker["manifest_sha256"] == digest(manifest), "APPROVAL_REQUIRED")
        start, end = timestamp(marker["approved_at"]), timestamp(marker["expires_at"])
        check(start <= now < end <= start + 86400, "APPROVAL_WINDOW")
    if fetch:
        check(set(m) == {"origin", "OwnerBTCFloor", "route", "tier3_locked", "purpose"}
              and m["purpose"] == "fetch-snapshot")
        lines = read(fd, "paper.env", 4096).decode("ascii").removesuffix("\n").split("\n")
        env = unique([line.split("=", 1) for line in lines])
        check(set(env) == {"APCA_API_BASE_URL", "APCA_API_KEY_ID", "APCA_API_SECRET_KEY"}
              and env["APCA_API_BASE_URL"] == ORIGIN
              and all(re.fullmatch(r"[!-~]{1,256}", v) for v in env.values()), "PAPER_ONLY")
        return digest(manifest)
    # Offline planning and health checks never open the stub.
    stub = os.stat("paper.env", dir_fd=fd, follow_symlinks=False)
    private(stub)
    check(stub.st_size == 0, "ENV_NOT_EMPTY")
    receipt, snapshot = read(fd, "receipt.json"), read(fd, "snapshot.json")
    snapshot_obj = decode(snapshot)
    if BUDGET in files:
        budget_hash = m.pop("sleeve_budget_sha256")
    else:
        check(amount(snapshot_obj["equity"]) <= 500, "SLEEVE_REQUIRED")
    if "quotes.json" in files:
        check(m.pop("quotes_sha256") == digest(read(fd, "quotes.json")))
    check(set(m) == {"origin", "OwnerBTCFloor", "route", "tier3_locked",
                     "receipt_sha256", "snapshot_sha256"} and
          m["receipt_sha256"] == digest(receipt) and m["snapshot_sha256"] == digest(snapshot))
    planner_inputs(decode(receipt), snapshot_obj, now)
    if BUDGET in files:
        sleeve_cash(fd, snapshot_obj, budget_hash)
    return digest(manifest)


def run(argv, audit=None, now=None):
    key = "healthy" if audit else "ready"
    try:
        check(len(argv) >= 2 and argv[0] == "--state-dir", "ARGUMENTS")
        flags = argv[2:]
        fetch = not audit and flags == ["--fetch-snapshot"]
        allowed = [] if audit else ["--dry-run=true", "--dry-run=false", "--require-approval"]
        if fetch:
            allowed = ["--fetch-snapshot"]
        check(set(flags) <= set(allowed) and len(set(flags)) == len(flags) and
              not {"--dry-run=true", "--dry-run=false"} <= set(flags), "ARGUMENTS")
        approval = bool(fetch or audit or "--dry-run=false" in flags or "--require-approval" in flags)
        if now is None:
            now = int(datetime.now(timezone.utc).timestamp())
        with root(argv[1]) as fd:
            before = identity(os.fstat(fd))
            files = inventory(fd, fetch)
            manifest = inspect(fd, files, now, approval, fetch)
            if audit:
                audit(fd, now, manifest)
            with root(argv[1]) as current:
                check(before == identity(os.fstat(current)) and files == inventory(current, fetch), "CHANGED")
        return {key: True}
    except Refusal as exc:
        return {key: False, "reason": str(exc)}
    except (OSError, ValueError, TypeError, KeyError, OverflowError, RecursionError):
        return {key: False, "reason": "INVALID_INPUT"}


def cli(audit=None):
    result = run(sys.argv[1:], audit)
    print(json.dumps(result, sort_keys=True, separators=(",", ":")))
    return int("reason" in result)


if __name__ == "__main__":
    sys.exit(cli())
