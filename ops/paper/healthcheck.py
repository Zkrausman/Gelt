"""Check a single supervised rehearsal cycle. Never contact a broker or release a claim."""

from decimal import Decimal, localcontext
import json
import os
import re
import statistics
import sys

from preflight import (CRYPTO, ETF, FLOOR, amount, check, cli, decode, digest, identity,
                       names, private, read, sleeve_cash, timestamp, DIRECTORY)


def fresh(fd, name, earliest, now):
    info = os.stat(name, dir_fd=fd, follow_symlinks=False)
    check(earliest <= info.st_mtime_ns // 10**9 <= now, "STALE_EVIDENCE")


def collars(fd, snapshot):
    if "quotes_sha256" not in decode(read(fd, "manifest.json", 4096)):
        return {}
    book = decode(read(fd, "quotes.json"))
    check(list(book) == ["max_age_ms", "quotes"] and type(book["max_age_ms"]) is int
          and 0 < book["max_age_ms"] <= 60000 and type(book["quotes"]) is list)
    quotes = {}
    for row in book["quotes"]:
        check(list(row) == ["symbol", "ts_utc", "bid", "ask", "bid_size", "ask_size"])
        symbol = row["symbol"]
        check(symbol in ETF | CRYPTO and symbol not in quotes)
        age = timestamp(snapshot["at"]) - timestamp(row["ts_utc"])
        check(0 <= age * 1000 <= book["max_age_ms"], "STALE_OR_MISSING_QUOTE")
        for field in ("bid", "ask", "bid_size", "ask_size"):
            check(re.fullmatch(r"(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,9})?", row[field])
                  and Decimal(row[field]) > 0)
        bid, ask = Decimal(row["bid"]), Decimal(row["ask"])
        check(bid < ask and (ask - bid) * 20000 <= (ask + bid) * 20, "SPREAD_SPIKE_VETO")
        quotes[symbol] = {"buy": ask, "sell": bid}
    check(quotes)
    return quotes


def limit_claim(order, quotes, receipt, snapshot):
    symbol, side = order["symbol"], order["side"]
    check(symbol in quotes and amount(order["limit_price"], 9) == quotes[symbol][side], "TORN_CLAIM")
    sleeve = "crypto" if symbol in CRYPTO else "etf"
    held = receipt[sleeve + "_held"]
    check(held and (side == "sell" or symbol == held), "TORN_CLAIM")
    target = min(amount(receipt[sleeve + "_cap"]), Decimal("225.00")) if symbol == held else Decimal("0.00")
    if side == "buy":
        with localcontext() as ctx:
            ctx.prec = 50  # Products of two 12+9 digit values, summed over a sleeve.
            exposure = amount(order["qty"], 9) * quotes[symbol][side]
            for row in snapshot["positions"]:
                if (row["symbol"] in CRYPTO) == (symbol in CRYPTO):
                    units = amount(row["qty"], 9)
                    if row["symbol"] == "BTC/USD":
                        units = max(Decimal(0), units - Decimal(FLOOR))
                    exposure += units * amount(row["price"], 9)
            check(exposure <= target, "CAP")
    identity = "|".join([receipt["as_of"], sleeve, symbol, side, digest(str(target).encode()),
                         "limit", order["time_in_force"], order["qty"], order["limit_price"]])
    check(order["client_order_id"] == "bb-" + digest(identity.encode())[:40], "TORN_CLAIM")


def budget_buy(order, spend, snapshot, receipt):
    symbol = order["symbol"]
    crypto = symbol in CRYPTO
    leg = "crypto" if crypto else "etf"
    check(symbol == receipt[leg + "_held"], "CAP")
    check(all((s in CRYPTO) != crypto for s in snapshot.get("pending_buys", [])), "PENDING_BUY")
    target = min(amount(receipt[leg + "_cap"]), Decimal("225.00"))
    exposure = Decimal(0)
    for row in snapshot["positions"]:
        if (row["symbol"] in CRYPTO) != crypto:
            continue
        units = amount(row["qty"], 9)
        if row["symbol"] == "BTC/USD":
            units -= Decimal(FLOOR)
        if units:
            check(row["symbol"] == symbol, "AWAIT_EXIT")
            exposure += units * amount(row["price"], 9)
    check(exposure + spend <= target, "CAP")
    if not exposure:
        check(spend >= (150 if crypto else 100), "ENTRY_FLOOR")
    if crypto:
        check(spend >= 10, "CRYPTO_MINIMUM")
    if order["type"] == "market":
        identity = "|".join([receipt["as_of"], leg, symbol, "buy", digest(str(target).encode())])
        check(order["client_order_id"] == "bb-" + digest(identity.encode())[:40], "TORN_CLAIM")


def claims(fd, earliest, now, expected, snapshot, quotes, receipt, virtual=None):
    before = identity(os.fstat(fd))
    private(os.fstat(fd), True)
    entries = names(fd, 32)
    check(entries, "EMPTY_JOURNAL")
    rows, orders, sleeves = [], {}, {}
    available = {row["symbol"]: min(amount(row["qty"], 9), amount(row["available"], 9))
                 for row in snapshot["positions"]}
    available["BTC/USD"] = available.get("BTC/USD", Decimal(0)) - Decimal(FLOOR)
    cash = Decimal(snapshot["free_cash"])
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
              order["time_in_force"] == ("gtc" if crypto else "day"))
        fields = ["client_order_id", "symbol", "side", "type", "time_in_force"]
        if order["type"] == "limit":
            fields += ["qty", "limit_price"]
            size = amount(order["qty"], 9)
            limit_claim(order, quotes, receipt, snapshot)
            if side == "buy" and virtual is None:
                check(all((s in CRYPTO) != crypto for s in snapshot.get("pending_buys", [])), "PENDING_BUY")
                cash -= size * quotes[symbol][side]
                check(cash >= 50, "RESERVE")
        else:
            check(order["type"] == "market" and (not quotes or side == "sell" and
                  not receipt["crypto_held" if crypto else "etf_held"]))
            value = "notional" if side == "buy" else "qty"
            fields.append(value)
            size = amount(order[value], 2 if side == "buy" else 9)
        check(list(order) == fields and json.dumps(order, separators=(",", ":")).encode() == raw, "TORN_CLAIM")
        check(size > 0)
        if side == "sell" and (virtual is not None or quotes or symbol == "BTC/USD"):
            check(available.get(symbol, 0) >= size, "OWNER_FLOOR" if symbol == "BTC/USD" else "INVENTORY_HELD")
            available[symbol] -= size
        if side == "buy":
            if virtual is not None:
                with localcontext() as ctx:
                    ctx.prec = 50
                    spend = size if order["type"] == "market" else size * quotes[symbol][side]
                    budget_buy(order, spend, snapshot, receipt)
                    cash -= spend
                    virtual -= spend
                    check(cash >= 0 and virtual >= 50, "RESERVE")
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
    snapshot = decode(read(fd, "snapshot.json"))
    policy = decode(read(fd, "manifest.json", 4096))
    virtual = None
    if "sleeve_budget_sha256" in policy:
        virtual = sleeve_cash(fd, snapshot, policy["sleeve_budget_sha256"])
    quotes = collars(fd, snapshot)
    receipt = decode(read(fd, "receipt.json"))
    journal = os.open("journal", DIRECTORY, dir_fd=fd)
    try:
        orders = claims(journal, earliest, now, meta["journal_sha256"], snapshot, quotes, receipt, virtual)
    finally:
        os.close(journal)
    raw = read(fd, "drift.json")
    fresh(fd, "drift.json", earliest, now)
    check(digest(raw) == meta["drift_sha256"], "DRIFT_HASH")
    drift(decode(raw), orders)


if __name__ == "__main__":
    sys.exit(cli(audit))
