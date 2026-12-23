"""Frozen Batch 16. Offline, descriptive, cutoff-safe Train+Val only."""
from fractions import Fraction as F
import json
import sys

from research.campaigns import batch14_defensive_crisis_etf_trainval as etf
from research.campaigns import batch15_crypto_regime_bench_trainval as crypto

b, require = crypto.b, crypto.b.require
LEAD, LOW, JOINT = "macro6_120", etf.VOL, "joint_downside"
BASE = "crypto_55_20"
WEIGHT = F(225, 500)


def crypto_returns(panel, dates, marks, positions, stress):
    """Revalue the frozen open book at UTC close, including actual entry/exit fees."""
    cash = F(225)
    units = F(0)
    held = previous = None
    returns = {}
    for i, (ts, mark, wanted) in enumerate(zip(dates, marks, positions, strict=True)):
        if held != wanted:
            if held:
                cash += units * F(panel[held][i]["o"]) * (1-F(25*stress, 10000))
            if wanted:
                rate = F(15*stress, 10000)
                size = b.b7.buy(cash, 225, rate, 150, 50)
                require(size > 0, "unfunded crypto position")
                cash -= size*(1+rate)
                units = size/F(panel[wanted][i]["o"])
            held = wanted
        require(cash >= 0 and mark == cash + (units*F(panel[held][i]["o"]) if held else 0),
                "crypto open reconciliation")
        close = cash + (units*F(panel[held][i]["c"]) if held else 0)
        if previous is not None:
            returns[ts] = close/previous-1
        previous = close
    return returns


def downside(spot, fund):
    require(len(spot) == len(fund) == 60, "need 60 pairs")
    return sum((min(F(0), WEIGHT*(a+c))**2 for a, c in zip(spot, fund, strict=True)), F(0))/60


def select(calendar, closes, returns, i, incumbent):
    """At open i, pair each prior ETF close with the last completed UTC day."""
    require(121 <= i < len(calendar), "ETF warmup")
    keys = [calendar[j]-b.DAY for j in range(i-59, i+1)]
    require(all(t in returns for t in keys), "missing paired day")
    spot = [returns[t] for t in keys]
    scores = {None: downside(spot, [F(0)]*60)}
    for symbol, values in closes.items():
        if values[i-1] > values[i-121]:
            changes = [values[j-1]/values[j-2]-1 for j in range(i-59, i+1)]
            scores[symbol] = downside(spot, changes)
    return min(scores, key=lambda s: (scores[s], s != incumbent, s or ""))


def monthly(calendar, closes, returns, start, lag):
    require(lag in (0, 1) and returns, "monthly scenario")
    first = min(returns)
    held = None
    fills = {}
    for i in range(121, len(calendar)-lag):
        if calendar[i-1] < start or b.iso(calendar[i-1])[:7] == b.iso(calendar[i-2])[:7]:
            continue
        if calendar[i-59]-b.DAY < first:
            continue
        held = select(calendar, closes, returns, i, held)
        fills[calendar[i+lag]] = held
    return fills


def joint(macro, calendar, closes, returns, dates, stress, lag):
    fills = monthly(calendar, closes, returns, dates[0], lag)
    # Batch 14 executes each target change once and carries the book over closures.
    held = None
    targets = []
    for ts in calendar:
        held = fills.get(ts, held)
        targets.append(held)
    # Targets already include lag. The replay variant only controls warmup.
    marks, _, info = etf.replay(macro, (calendar, targets), LOW, dates, 225, stress, 0)
    require(not info["refusals"], "cannot carry a refused monthly target")
    return marks, info["sides"], info["fees_usd"], len(fills)


def summary(path, dates, etf_book, coin_sides, coin_fees):
    marks, sides, fees, decisions = etf_book
    require(path[-1] >= 50 and sides % 2 == coin_sides % 2 == 0, "unfinished sleeves")
    audit = b.audit(path, dates)
    return dict(net=audit["exact"]["net"], max_dd=audit["exact"]["max_dd"],
                hard=audit["hard"], peak=audit["peak"], etf_entries=sides//2,
                crypto_entries=coin_sides//2, etf_fees_usd=str(fees), crypto_fees_usd=str(coin_fees),
                monthly_decisions=decisions, final_usd=str(path[-1]), etf_final_usd=str(marks[-1]))


def delta(row, reference):
    return {key: str(100*(F(row[key])-F(reference[key]))) for key in ("net", "max_dd")}


def reject(row, lead, stress, lag):
    reasons = []
    if (stress == 2 or lag) and F(row["max_dd"]) >= F(3, 20):
        reasons.append("drawdown")
    if row["hard"]["count"] or row["peak"]["count"]:
        reasons.append("breaker")
    if not row["etf_entries"] or not row["crypto_entries"]:
        reasons.append("unfunded")
    if F(lead["net"])-F(row["net"]) > F(5, 100) and F(row["max_dd"]) >= F(lead["max_dd"]):
        reasons.append("return_shortfall")
    return reasons


def campaign(macro, panels, dates=b.DATES):
    calendar, low_targets = etf.plan(macro, LOW)
    require(tuple(dates) == b.DATES and b.identity(list(calendar)) == b.b8.SESSION_PIN
            and calendar[-1] == dates[-1] < b.END and set(panels) == set(b.VENUES),
            "cutoff alignment")
    closes = {s: [F(row["c"]) for row in rows] for s, rows in macro.items()}
    scenarios = []
    for stress in etf.COSTS:
        for lag in (0, 1):
            lead, _, sides, fees = crypto.delayed.replay(macro, stress, False, lag=lag, dates=dates)
            low, _, info = etf.replay(macro, (calendar, low_targets), LOW, dates, 225, stress, lag)
            books = {LEAD: (lead, sides, fees, None),
                     LOW: (low, info["sides"], info["fees_usd"], None)}
            for venue in b.VENUES:
                panel = panels[venue]
                for kind in (BASE, crypto.CAP):
                    if kind == BASE:
                        spot, positions, count, cost = crypto.delayed.replay(
                            panel, stress, True, lag=lag, dates=dates)
                    else:
                        spot, positions, receipt = crypto.replay(panel, dates, kind, 225, stress, lag)
                        count, cost = receipt["sides"], receipt["fees_usd"]
                    returns = crypto_returns(panel, dates, spot, positions, stress)
                    books[JOINT] = joint(macro, calendar, closes, returns, dates, stress, lag)
                    results = {name: summary(crypto.delayed.account(book[0], spot), dates,
                                             book, count, cost) for name, book in books.items()}
                    candidate = results[JOINT]
                    scenarios.append(dict(venue=venue, crypto=kind, stress=stress, lag=lag,
                                          books=results, delta_pp={k: delta(candidate, results[k])
                                                                   for k in (LEAD, LOW)},
                                          reject=reject(candidate, results[LEAD], stress, lag)))
    return dict(status="NOT_QUALIFIED", tier3_locked=True, route="ROUTE_SHADOW_ONLY",
                scope="Train+Val", holdout_accessed=False, paid_usd=0, owner_btc_excluded="0.000207247",
                initial_usd=500, reserve_usd=50, sleeve_cap_usd=225, days=len(dates),
                start=b.iso(dates[0]), end_exclusive=b.iso(b.END), scenarios=scenarios,
                rejected=any(row["reject"] for row in scenarios))


def run():
    report = campaign(*crypto.prior.inputs())
    report["inputs"] = {"macro": dict(manifest_sha256=b.b8.PIN, sessions_sha256=b.b8.SESSION_PIN)}
    for venue, (pin, payloads) in crypto.prior.PINS.items():
        report["inputs"][venue] = dict(manifest_sha256=pin, trainval=payloads,
                                       bars_per_symbol=len(b.DATES), gaps=0)
    return report


def markdown(report):
    lines = ["# Batch 16 — Monthly joint downside", "",
             "Train+Val only, 2023-03-05 through 2025-09-10. NOT_QUALIFIED · ROUTE_SHADOW_ONLY · Tier 3 locked.",
             "", "Joint selector rejected in %d of %d matched scenarios." %
             (sum(bool(r["reject"]) for r in report["scenarios"]), len(report["scenarios"])),
             "", "Each cell shows combined net % / maximum drawdown % / funded ETF entries / "
             "hard and peak episode counts. Percentages truncate to six places. "
             "Lag is one additional session in each market. The JSON contains exact fractions and deltas.",
             "", "|Venue|Crypto|Cost|Lag|Macro-6 120|Low vol|Joint|Joint rejection|",
             "|---|---|---:|---:|---|---|---|---|"]
    for row in report["scenarios"]:
        cells = [row["venue"], row["crypto"], str(row["stress"])+"×", str(row["lag"])]
        for name in (LEAD, LOW, JOINT):
            book = row["books"][name]
            cells.append("%s / %s / %d / %d+%d" % (b.pct(F(book["net"])), b.pct(F(book["max_dd"])),
                         book["etf_entries"], book["hard"]["count"], book["peak"]["count"]))
        lines.append("|" + "|".join(cells + [", ".join(row["reject"]) or "none"]) + "|")
    lines.extend(["", "## Joint minus control, percentage points", "",
                  "Negative return differences mean lower returns. Positive drawdown differences mean deeper losses.",
                  "", "|Control|Net range|Maximum drawdown range|", "|---|---:|---:|"])
    for name in (LEAD, LOW):
        ranges = []
        for key in ("net", "max_dd"):
            values = [F(row["delta_pp"][name][key])/100 for row in report["scenarios"]]
            ranges.append(b.pct(min(values)) + " to " + b.pct(max(values)))
        lines.append("|" + "|".join([name, *ranges]) + "|")
    lines.extend(["", "The return shortfall rule rejects a deficit over five percentage points "
                  "without strictly lower drawdown than the matched lead. See "
                  "[FLEET-690](../specs/FLEET-690.md) for the full protocol."])
    return "\n".join(lines) + "\n"


if __name__ == "__main__":
    sys.addaudithook(b.offline)
    require(len(sys.argv) == 1, "no overrides")
    print(json.dumps(run(), sort_keys=True, indent=2, allow_nan=False))
