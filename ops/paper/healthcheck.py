"""Check a single supervised rehearsal cycle. Never contact a broker or release a claim."""

from decimal import Decimal
import json
import os
import re
import statistics
import sys

from preflight import (CRYPTO, ETF, FLOOR, amount, check, cli, decode, digest, identity,
                       names, private, read, timestamp, DIRECTORY)


def fresh(fd, name, earliest, now):
    info = os.stat(name, dir_fd=fd, follow_symlinks=False)
    check(earliest <= info.st_mtime_ns // 10**9 <= now, "STALE_EVIDENCE")


def claims(fd, earliest, now, expected, sellable_btc):
    before = identity(os.fstat(fd))
    private(os.fstat(fd), True)
    entries = names(fd, 32)
    check(entries, "EMPTY_JOURNAL")
    rows, orders, sleeves = [], {}, {}
    for name in sorted(entries):
        raw = read(fd, name, 2048)
        fresh(fd, name, earliest, now)
        rows.append(f"{name} {digest(raw)}\n")
        if name in {"crypto-buy.json", "etf-buy.json"}:
            continue
        order = decode(raw)
        key, symbol, side = order["client_order_id"], order["symbol"], order["side"]
        check(re.fullmatch("bb-[0-9a-f]{40}", key) and name == key + ".json", "TORN_CLAIM")
        crypto = symbol in CRYPTO
        check(symbol in CRYPTO | ETF and side in ("buy", "sell") and
              order["type"] == "market" and order["time_in_force"] == ("gtc" if crypto else "day"))
        value = "notional" if side == "buy" else "qty"
        check(list(order) == ["client_order_id", "symbol", "side", "type", "time_in_force", value]
              and json.dumps(order, separators=(",", ":")).encode() == raw, "TORN_CLAIM")
        size = amount(order[value], 2 if side == "buy" else 9)
        check(size > 0)
        if symbol == "BTC/USD" and side == "sell":
            sellable_btc -= size
            check(sellable_btc >= 0, "OWNER_FLOOR")
        if side == "buy":
            sleeve = "crypto-buy.json" if crypto else "etf-buy.json"
            check(sleeve not in sleeves and sleeve in entries and read(fd, sleeve, 2048) == raw,
                  "TORN_CLAIM")
            sleeves[sleeve] = key
        orders[key] = (symbol, side)
    check(entries == {k + ".json" for k in orders} | sleeves.keys(), "TORN_CLAIM")
    check(expected == digest("".join(rows).encode()) and before == identity(os.fstat(fd)),
          "JOURNAL_HASH")
    return orders


def bps(text):
    check(re.fullmatch(r"-?(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,12})?", text))
    return Decimal(text)


def drift(report, orders):
    check(report["fail_closed"] is False and bps(report["threshold_bps"]) == 10)
    median = bps(report["median_abs_drift_bps"])
    check(median <= 10 and report.get("reason") != "SLIPPAGE_DRIFT" and
          report.get("recommend_action") != "DEMOTE_SLIPPAGE_DRIFT", "SLIPPAGE_DRIFT")
    check(set(report) == {"fail_closed", "threshold_bps", "median_abs_drift_bps", "matched",
                          "unmatched_shadow", "fills"})
    check(type(report["matched"]) is int and type(report["unmatched_shadow"]) is int and
          report["unmatched_shadow"] >= 0 and type(report["fills"]) is list and
          report["matched"] == len(report["fills"]) == len(orders) > 0)
    totals = []
    for row in report["fills"]:
        fields = {"idempotency_key", "symbol", "side", "fill_bps", "fee_bps", "slippage_bps",
                  "abs_fill_bps", "abs_fee_bps", "abs_slippage_bps"}
        check(set(row) == fields)
        check(orders.pop(row["idempotency_key"]) == (row["symbol"], row["side"]))
        fill, fee, slip = (bps(row[k + "_bps"]) for k in ("fill", "fee", "slippage"))
        check(abs(fill + fee - slip) <= Decimal("1e-12") and
              [abs(fill), abs(fee), abs(slip)] ==
              [bps(row["abs_" + k + "_bps"]) for k in ("fill", "fee", "slippage")])
        totals.append(abs(slip))
    actual = statistics.median(totals)
    check(actual <= 10, "SLIPPAGE_DRIFT")
    check(0 <= median and abs(actual - median) <= Decimal("5e-13"))


def audit(fd, now, manifest):
    meta = decode(read(fd, "journal.json", 4096))
    check(set(meta) == {"heartbeat_utc", "claims_utc", "drift_utc", "journal_sha256",
                        "drift_sha256", "manifest_sha256", "breaker_latched", "tier3_locked"})
    check(meta["tier3_locked"] is True and meta["manifest_sha256"] == manifest)
    check(meta["breaker_latched"] is False, "BREAKER")
    heartbeat = timestamp(meta["heartbeat_utc"])
    check(0 <= now - heartbeat <= 300, "STALE_HEARTBEAT")
    approval = decode(read(fd, "OWNER_APPROVED", 1024))
    earliest = max(now - 300, timestamp(approval["approved_at"]))
    check(earliest <= timestamp(meta["claims_utc"]) <= timestamp(meta["drift_utc"])
          <= heartbeat, "STALE_EVIDENCE")
    fresh(fd, "journal.json", earliest, now)
    # Never credit buys or reuse the same free inventory across sell claims.
    sellable = Decimal(0)
    for row in decode(read(fd, "snapshot.json"))["positions"]:
        if row["symbol"] == "BTC/USD":
            sellable = min(amount(row["qty"], 9), amount(row["available"], 9)) - Decimal(FLOOR)
    journal = os.open("journal", DIRECTORY, dir_fd=fd)
    try:
        orders = claims(journal, earliest, now, meta["journal_sha256"], sellable)
    finally:
        os.close(journal)
    raw = read(fd, "drift.json")
    fresh(fd, "drift.json", earliest, now)
    check(digest(raw) == meta["drift_sha256"], "DRIFT_HASH")
    drift(decode(raw), orders)


if __name__ == "__main__":
    sys.exit(cli(audit))
