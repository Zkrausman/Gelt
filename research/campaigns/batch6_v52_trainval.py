"""One offline Batch 6 attempt. Only externally pinned custodian exports."""
import argparse
from fractions import Fraction
from pathlib import Path
import sys

from research.agent_discover import researcher
from research.agent_discover.__main__ import persist
from research.factory import custodian, generator, projection, screener
from research.factory.__main__ import record_missing
from research.factory.ledger import decode, digest, encode, experiment, identity
from research.intake import v5_2 as rules

ROOT = Path(__file__).resolve().parents[2] / ".cache" / "batch6-v52"
DAY = projection.DAY
# Topic references from the repository's paper sweep, not claims of replication.
TREND = "https://arxiv.org/abs/2511.00665"
REVERSION = "https://arxiv.org/abs/2109.10662"
WINDOW = (1677974400, 1728000000, 1744675200, 1761350400)


FAMILY = "1fb9022dd44f35af9476260b0c413076000bfd4394ed72eeaa579797777d2de2"
BATCH = "1eb9f467ff27f40dfb713701be5c20d2f766a1425294eb8af1d9a231de80f27f"


def proposals():
    for row in generator.grammar_v52("1h"):
        p = row["packet"]
        p.update(window=168, atr_period=48, atr_mult_bps=50000, target_vol_bps=75)
        if p["feature"] == rules.REGIME:
            p.update(top_k=1, vol_cap_bps=150)
        if p["feature"] == rules.PAIRS:
            p.update(band_mult_bps=30000)
        row["citations"] = [REVERSION if p["feature"] == rules.PAIRS else TREND]
        yield row


def freeze():
    rows = list(proposals())
    pins = [identity(generator.compile_rule(r["packet"])) for r in rows]
    return dict(trials=len(rows), family=identity(sorted(pins)), packets=pins,
                proposals_sha256=digest(b"".join(map(encode, rows))),
                cost_bps={s: generator.cost(s) for s in rules.UNIVERSE}, stress=[1, 2, 3])


def coverage(meta):
    gaps = projection.calendar_gaps(meta)
    absent = set().union(*gaps.values())
    incomplete = {t//DAY for t in absent if t >= meta["validation"]}
    # A missing midnight also invalidates yesterday's next-open mark.
    lost = incomplete | {t//DAY-1 for t in absent if t > meta["validation"] and t % DAY == 0}
    days = (meta["end"] - meta["validation"])//DAY
    # Every packet has the same warmup. Require full-panel coverage even
    # when the ordered pair alone could survive another asset's outage.
    warmup = max(screener._ready52(r["packet"]) for r in proposals()) * 3600
    clean = sum(day-warmup >= meta["start"] and
                not any(day-warmup <= t <= day+DAY for t in absent)
                for day in range(meta["validation"], meta["end"], DAY))
    return dict(clean_days=clean, expected=(meta["end"]-meta["start"])//3600,
                missing_by_symbol={s: len(g) for s, g in gaps.items()},
                missing_buckets=len(absent), incomplete_days=len(incomplete),
                validation_days=days, adjacent_days_upper_bound=days-len(lost))


def turnover(packet, panel, validation):
    """Attribute one-way notional to the primary book, without scoring returns."""
    keys = packet["symbols"]
    first = (validation-panel[keys[0]][0]["ts"])//3600
    drift = [Fraction(0)] * len(keys)
    total, sides = Fraction(0), 0
    for i, weights in enumerate(screener.targets(packet, panel, first)):
        if i < first:
            continue
        target = [Fraction(w, 10000) for w in weights]
        changes = [abs(w-d) for w, d in zip(target, drift)]
        total += sum(changes)
        sides += sum(bool(x) for x in changes)
        marked = []
        for s, w in zip(keys, target):
            bars = panel[s]
            price = bars[i+1]["o"] if i+1 < len(bars) else bars[i]["c"]
            marked.append(w * Fraction(price) / Fraction(bars[i]["o"]))
        gross = 1 - sum(target) + sum(marked)
        drift = [w/gross for w in marked]
    return float(total + sum(drift)), sides + sum(bool(x) for x in drift)


def inputs(args):
    primary = projection.header(args.primary, args.primary_pin, "coinbase")
    other = projection.header(args.overlap, args.overlap_pin, "alpaca")
    if (primary["synthetic"] != args.fixture or other["synthetic"] != args.fixture
            or any(m["timeframe"] != "1h" or set(m["trainval"]) != set(rules.UNIVERSE)
                   for m in (primary, other))
            or primary.get("overlap_sha256", args.overlap_pin) != args.overlap_pin
            or primary["source_sha256"] == other["source_sha256"]):
        raise ValueError("panel mismatch")
    fields = ("start", "validation", "end", "holdout_end")
    if not args.fixture and tuple(primary[k] for k in fields) != WINDOW:
        raise ValueError("unexpected campaign window")
    parent = decode(projection.read(args.overlap / "parent.json", 1 << 20))
    entries = {s: parent["series"][s+":1Hour"] for s in rules.UNIVERSE}
    if (identity(parent) != other["source_sha256"] or tuple(other[k] for k in fields)
            != custodian.window(entries, "1h", primary, args.fixture)):
        raise ValueError("incorrect overlap calendar")
    request = researcher.brief(args.brief, args.brief_pin, primary, args.primary_pin)
    refs = request["references"]
    if refs.get(TREND) != "trend" or refs.get(REVERSION) != "reversion":
        raise ValueError("missing approved topics")
    raw = researcher.validate(dict(brief_sha256=identity(request), proposals=list(proposals())), request)
    return primary, other, raw


def run(args):
    frozen = freeze()
    out = dict(screening="NOT_SCORED", status="NOT_QUALIFIED", emitted=0,
               source="SYNTHETIC" if args.fixture else "HISTORICAL_REQUEST", **frozen)
    if frozen["family"] != FAMILY or frozen["proposals_sha256"] != BATCH:
        return dict(out, reason="PREREGISTRATION_MISMATCH")
    if not all((args.primary, args.primary_pin, args.overlap, args.overlap_pin,
                args.brief, args.brief_pin)):
        return dict(out, reason="PINNED_TRAIN_VAL_PROJECTIONS_AND_BRIEF_REQUIRED")
    try:
        primary, other, raw = inputs(args)
        out.update(coverage=coverage(other), primary_pin=args.primary_pin,
                   overlap_pin=args.overlap_pin, brief_pin=args.brief_pin)
        # One private reservation per checkout. No caller-selected retry directory.
        root = ROOT.with_name(ROOT.name+"-fixture") if args.fixture else ROOT
        if root.resolve() != root or any(not custodian.disjoint(root, p.resolve())
                                        for p in (args.primary, args.overlap, args.brief)):
            raise ValueError("invalid reservation")
        root.mkdir(mode=0o700, parents=True, exist_ok=False)
        path = root / "proposals.jsonl"
        persist(path, raw)
        candidates, missing, trials = generator.intake(path, None, 8)
        if digest(raw) != frozen["proposals_sha256"] or trials != 3:
            raise ValueError("family changed")
        if missing:
            record_missing(root / "missing_primitives.jsonl", missing, frozen["family"])
            return dict(out, reason="NOT_REPRESENTABLE", missing_count=len(missing))
        if [c["sha256"] for c in candidates] != frozen["packets"]:
            raise ValueError("packet mismatch")
        sealed = {k: primary[k] for k in ("source_sha256", "timeframe", "end", "holdout_end")}
        registration = dict(out, projection=primary, sealed=sealed, holdout=identity(sealed))
        with experiment(root / "ledger.jsonl", registration) as receipt:
            receipt.update(out, missing_count=0)
            panel = projection.load(args.primary, primary, rules.UNIVERSE)
            overlap = projection.load(args.overlap, other, rules.UNIVERSE)
            if out["coverage"]["clean_days"] < 160:
                receipt.update(reason="INSUFFICIENT_CLEAN_DAYS")
            else:
                cut = primary["validation"]
                # After verifying the actual per-symbol omissions, split every
                # book at any panel outage, even when neither pair leg is absent.
                excluded = frozenset().union(*overlap.gaps.values())
                overlap.gaps = dict.fromkeys(rules.UNIVERSE, excluded)
                result = screener.screen(candidates, trials, panel, overlap, cut,
                                         projection.roster(args.primary, primary))
                for row, candidate in zip(result["candidates"], candidates, strict=True):
                    if row["overlap"]["overlap_days"] != out["coverage"]["clean_days"]:
                        raise ValueError("inconsistent overlap calendar")
                    amount, sides = turnover(candidate["packet"], panel, cut)
                    if sides != row["sides"] or row["sha256"] != candidate["sha256"]:
                        raise ValueError("turnover attribution mismatch")
                    row.update(turnover=amount, feature=candidate["packet"]["feature"])
                receipt.update(screening="SYNTHETIC_ONLY" if args.fixture else "TRAIN_VAL_ONLY",
                               inference=result["family"], candidates=result["candidates"])
        return receipt
    except FileExistsError:
        return dict(out, reason="ATTEMPT_RESERVED")
    except ValueError as exc:
        if str(exc) == "invalid or excessive overlap gaps":
            return dict(out, reason="INVALID_OR_EXCESSIVE_OVERLAP_GAPS")
        return dict(out, reason="INVALID_INPUT_OR_INCOMPLETE_ATTEMPT")
    except (OSError, KeyError, TypeError, AttributeError, ArithmeticError, RecursionError):
        return dict(out, reason="INVALID_INPUT_OR_INCOMPLETE_ATTEMPT")


def main(argv=None):
    parser = argparse.ArgumentParser(allow_abbrev=False)
    for name in ("primary", "overlap", "brief"):
        parser.add_argument("--"+name, type=Path)
        parser.add_argument("--"+name+"-pin")
    parser.add_argument("--fixture", action="store_true")
    result = run(parser.parse_args(argv))
    sys.stdout.write(encode(result).decode())
    return 2 if result["screening"] == "NOT_SCORED" else 0


if __name__ == "__main__":
    sys.exit(main())
