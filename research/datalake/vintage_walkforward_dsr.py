"""Offline Batch 21 falsification on pinned, invented release and open panels."""
import argparse
from bisect import bisect_left
from datetime import date, timedelta
from fractions import Fraction as F
from math import copysign, isfinite, sqrt
import os
from pathlib import Path
import sys
import tempfile

if not __package__:
    sys.path.insert(0, str(Path(__file__).resolve().parents[2]))

from research.campaigns import batch21_vintage_macro_signals as batch
from research.datalake import sloos_vintage as survey, vintage_ingest as ingest
from research.datalake.vintage_cftc import require
from research.datalake.vintage_eval_cli import check_path
from research.factory.ledger import decode, encode
from research.portfolio import orthogonal_gate as gate


SEAL = "batch21-vintage.seal.json"
FOLD = 13
MIN_WEEKS = 4 * FOLD
FEES = {"btc": 25, "etf": 10}
SCHEMA = "gelt.batch21.synthetic.v1"


def validate(packet):
    require(type(packet) is dict and packet.keys() == {"schema", "batch21", "sloos"}
            and packet["schema"] == SCHEMA, "synthetic bundle required")
    # Validate every source row before any as-of join, exclusion or fold.
    btc, positions, etf, prints = batch.validated(packet["batch21"])
    surveys = survey.releases(packet["sloos"])
    start = btc[0].at.date()
    weeks, tail = divmod(len(btc) - 1, 7)
    require(start.weekday() == 0 and not tail and 1 <= weeks <= 156, "whole Monday weeks")
    require([r.at.date() for r in etf] == [r.at.date() for r in btc if r.at.weekday() < 5],
            "complete synthetic weekday panel")
    return btc, positions, etf, prints, surveys, weeks


def etf_signal(at, prints, surveys):
    i = bisect_left(surveys, at, key=lambda item: item[0])
    inflation = prints.as_of(at)
    if not i or inflation is None:
        return None
    known, reading = surveys[i-1]
    if (at - known > timedelta(days=120) or
            at.date() - date.fromisoformat(reading["obs_date"]) > timedelta(days=180)):
        return None
    return inflation.inflation_gate and not reading["veto"]


def plan(records, signals, stride, weeks):
    """Expand training by one fold at a time. Never fit or rank on forward returns."""
    btc = stride == 7
    targets, folds = [], []
    active = False
    trained = 0
    missing = 0
    for i, (record, signal) in enumerate(zip(records[:-1], signals, strict=True)):
        scheduled = not btc or batch.scheduled(record.at.date())
        if i >= FOLD * stride:
            if i % (FOLD * stride) == 0:
                end = min(weeks, i // stride + FOLD)
                folds.append(dict(train_decisions=trained, start=record.at.isoformat(),
                                  end=records[end * stride].at.isoformat(), weeks=end - i // stride,
                                  missing=0, active_opens=0))
            fold = folds[-1]
            if signal is None:
                missing += 1
                fold["missing"] += 1
                active = False
            elif scheduled:
                active = fold["train_decisions"] > 0 and signal
            fold["active_opens"] += int(active)
            targets.append(active)
        if scheduled and signal is not None:
            trained += 1
    return dict(folds=folds, missing=missing, targets=targets + [False])


def weekly_marks(records, trades, stride):
    """Reprice the existing simulator's book before Monday trades, after terminal exit."""
    events = {trade["at"]: trade for trade in trades}
    cash = batch.CAP
    units = ()
    marks = []
    for i, record in enumerate(records):
        if i % stride == 0 and i < len(records)-1:
            marks.append(cash + sum(q*p for q, p in zip(units, record.prices)))
        event = events.get(record.at.isoformat())
        if event:
            cash = F(event["cash_usd"])
            if event["action"] == "enter":
                per_leg = F(event["gross_usd"]) / len(record.prices)
                units = tuple(per_leg / p for p in record.prices)
            else:
                units = ()
    require(not units, "open position")
    return marks + [cash]


def replay(records, plan, symbols, side_bp):
    stride = 7 if symbols == batch.BTC else 5
    records = records[FOLD * stride:]
    book = batch.simulate(records, plan["targets"], symbols, side_bp)
    marks = weekly_marks(records, book.pop("trades"), stride)
    require(marks[-1] == F(book["final_usd"]), "terminal cash")
    returns = [b/a - 1 for a, b in zip(marks, marks[1:])]
    folds = []
    for i, fold in enumerate(plan["folds"]):
        left = i * FOLD
        right = left + fold["weeks"]
        folds.append(dict(fold, net_return=str(marks[right]/marks[left] - 1)))
    book.update(folds=folds, weekly_returns=list(map(str, returns)))
    return book, returns


def moments(xs):
    # Keep the central sums rational. Take square roots only of scale-free ratios.
    n = len(xs)
    mean = sum(xs, F(0)) / n
    centered = [x - mean for x in xs]
    m2, m3, m4 = (sum(x**k for x in centered) / n for k in (2, 3, 4))
    if not m2:
        return None
    sr = copysign(sqrt(mean**2 * (n-1) / (n*m2)), mean)
    skew = copysign(sqrt(m3**2 / m2**3), m3)
    return sr, skew, float(m4 / m2**2)


def inference(paths, covered):
    """Compare exactly the two enumerated synthetic sleeves at the same fee tier."""
    require(paths.keys() == FEES.keys(), "trial panel")
    n = len(paths["btc"])
    require(len(paths["etf"]) == n, "unaligned trial panel")
    reason = None
    if not covered:
        reason = "INCOMPLETE_RELEASE_COVERAGE"
    elif n < MIN_WEEKS or any(sum(x != 0 for x in xs) < FOLD for xs in paths.values()):
        reason = "INSUFFICIENT_OBSERVATIONS"
    elif paths["btc"] == paths["etf"]:
        reason = "DUPLICATE_TRIAL"
    stats = {} if reason else {name: moments(xs) for name, xs in paths.items()}
    if not reason and None in stats.values():
        reason = "UNDEFINED_DISPERSION"
    if reason:
        return {name: dict(dsr=None, reason=reason, weeks=n) for name in paths}
    hurdle = gate._hurdle(list(stats.values()), n, len(stats))
    result = {}
    for name, values in stats.items():
        score = gate._dsr(values, n, hurdle)
        if score is None or not isfinite(score):
            score = None
        result[name] = dict(weeks=n, weekly_sharpe=values[0], skew=values[1], kurtosis=values[2],
                            hurdle=hurdle, dsr=score, reason="UNDEFINED_VARIANCE" if score is None else None)
    return result


def evaluate(packet):
    btc, positions, etf, prints, surveys, weeks = validate(packet)
    result = dict(**batch.POLICY, schema="gelt.batch21.walkforward.v1", evidence="SYNTHETIC_ONLY",
                  activation=False, holdout_materialized=False, holdout_accessed=False,
                  cutoff_utc=ingest.CUTOFF, contract_code=batch.STANDARD_CODE,
                  contract_size_btc=batch.STANDARD_SIZE, training_weeks=FOLD, fold_weeks=FOLD,
                  synthetic_trials=len(FEES), cumulative_trials=None, cumulative_dsr=None,
                  minimum_dsr=gate.MIN_DSR, disposition="REJECT_UNPROVEN", qualified=False,
                  reasons=["NO_VERIFIED_CUMULATIVE_TRIALS"], stress={})
    if weeks <= FOLD:
        result["reasons"].append("NO_FORWARD_WINDOW")
        return result
    signals = []
    for record in btc[:-1]:
        delta = positions.delta(record.at)
        signals.append(None if delta is None else delta > 0)
    plans = {"btc": plan(btc, signals, 7, weeks),
             "etf": plan(etf, [etf_signal(r.at, prints, surveys) for r in etf[:-1]], 5, weeks)}
    covered = all(not p["missing"] and p["folds"][0]["train_decisions"] for p in plans.values())
    # Count runs on the entire survey prefix, including vetoes before price coverage.
    episodes = survey.evaluate(packet["sloos"], as_of_utc=packet["batch21"]["etf_opens"][-2]["open_utc"])
    result["veto_starts"] = episodes["episode_releases_utc"]
    if not episodes["ready_for_preregistered_screen"]:
        result["reasons"].append("INSUFFICIENT_VETO_EPISODES")
        covered = False
    for multiple in (1, 2, 3):
        books, paths = {}, {}
        for name, records, symbols in (("btc", btc, batch.BTC), ("etf", etf, batch.ETF)):
            books[name], paths[name] = replay(records, plans[name], symbols, multiple * FEES[name])
        scores = inference(paths, covered)
        for name, book in books.items():
            book.update(scores[name])
            flags = []
            if book["dsr"] is None or book["dsr"] < gate.MIN_DSR:
                flags.append(book["reason"] or "LOW_DSR")
            if F(book["net_return"]) <= 0:
                flags.append("NONPOSITIVE_NET")
            if any(F(fold["net_return"]) <= 0 for fold in book["folds"]):
                flags.append("UNSTABLE_FOLDS")
            book["flags"] = flags
            if flags:
                result["disposition"] = "REJECT_WEAK_OR_OVERFIT"
                result["reasons"].append(f"{name}_{multiple}x")
        result["stress"][f"{multiple}x"] = books
    return result


def run(bundle, pin, out):
    bundle, out = bundle.absolute(), out.absolute()
    for path in (bundle, out):
        check_path(path)
        require(not any(s in path.as_posix().lower() for s in ("holdout", ".env", "gelt-datalake")),
                "unsafe path")
        ingest.local_path(path)
    require(not os.path.lexists(out) and bundle.lstat().st_nlink == 1, "invalid staging")
    packet = decode(ingest.checked(bundle, pin, batch.MAX_BYTES))
    raw = encode(dict(evaluate(packet), bundle_sha256=pin))
    with tempfile.TemporaryDirectory(dir=out.parent) as folder:
        stage = Path(folder)
        (stage / SEAL).write_bytes(raw)
        require(not os.path.lexists(out), "existing destination")
        stage.rename(out)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    for flag in ("--bundle", "--sha256", "--out"):
        parser.add_argument(flag, type=str if flag == "--sha256" else Path, required=True, action=survey.Once)
    args = parser.parse_args(argv)
    try:
        run(args.bundle, args.sha256, args.out)
    except (ValueError, OSError, TypeError, ArithmeticError, RecursionError):
        sys.exit("NOT_SCORED: invalid synthetic bundle, pin or output directory")


if __name__ == "__main__":
    sys.addaudithook(batch.offline)
    main()
