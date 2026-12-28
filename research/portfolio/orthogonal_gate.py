"""Offline pre-cutoff bench screen. Read a single frozen JSON document on stdin."""
from datetime import date
from decimal import Context, Decimal, InvalidOperation, localcontext
import json
from math import e, gcd, sqrt
import re
from statistics import NormalDist, stdev
import sys


SCHEMA = "gelt.research.orthogonal_gate.v1"
CUTOFF = date(2025, 9, 11)
MAX_SERIES = 6
MAX_BATCH = 8
MIN_DSR = 0.95
NORMAL = NormalDist()
GAMMA = 0.5772156649015329
SCALE = 10**24
ELIGIBLE = "ELIGIBLE_ORTHOGONAL"
CORRELATED = "REJECT_CORRELATED"
WEAK = "REJECT_DSR"


def _day(value):
    if type(value) is not str or not re.fullmatch(r"[0-9]{4}-[0-9]{2}-[0-9]{2}(?:T00:00:00Z)?", value):
        raise ValueError("expected UTC day")
    day = date.fromisoformat(value[:10])
    if day >= CUTOFF:
        raise ValueError("date outside permitted window")
    return day


def _units(value):
    if type(value) not in (int, float, Decimal):
        raise ValueError("expected numeric return")
    number = Decimal(str(value))
    if not number.is_finite() or not -1 <= number <= 10**12 or number.as_tuple().exponent < -24:
        raise ValueError("invalid daily return")
    return int(number * SCALE)


def _series(rows, calendar=None):
    if type(rows) is not list or not 1 <= len(rows) <= 24000:
        raise ValueError("expected daily observations")
    days, values = [], []
    for row in rows:
        if type(row) is not dict or row.keys() != {"timestamp", "return"}:
            raise ValueError("invalid observation")
        day = _day(row["timestamp"])
        if days and day <= days[-1]:
            raise ValueError("expected strictly increasing UTC session dates")
        days.append(day)
        values.append(_units(row["return"]))
    if calendar is not None and days != calendar:
        raise ValueError("unaligned observation window")
    return days, values


def _ranks(values):
    """Twice the one-based midrank, so ties and comparisons stay exact."""
    order = sorted(range(len(values)), key=values.__getitem__)
    ranks = [0] * len(values)
    i = 0
    while i < len(order):
        j = i + 1
        while j < len(order) and values[order[j]] == values[order[i]]:
            j += 1
        for k in range(i, j):
            ranks[order[k]] = i + 1 + j
        i = j
    return ranks


def _pearson(x, y):
    """Signed r and strict r < 7/20, decided before conversion to float."""
    n = len(x)
    sx, sy = sum(x), sum(y)
    cross = n * sum(a * b for a, b in zip(x, y, strict=True)) - sx * sy
    norm = (n * sum(a*a for a in x) - sx*sx) * (n * sum(b*b for b in y) - sy*sy)
    if not norm:
        return None, False
    magnitude = sqrt(cross * cross / norm)
    return (-magnitude if cross < 0 else magnitude), cross < 0 or 400 * cross**2 < 49 * norm


def _correlations(x, y):
    pearson, linear = _pearson(x, y)
    spearman, ranked = _pearson(_ranks(x), _ranks(y))
    return dict(pearson=pearson, spearman=spearman, passes=linear and ranked)


def _underwater(lead):
    """Compare the exact compounded lead since its last peak, including day one."""
    numerator = denominator = 1
    indices = []
    for i, x in enumerate(lead):
        if x == -SCALE:
            indices.extend(range(i, len(lead)))
            break
        common = gcd(x, SCALE)
        numerator *= (SCALE + x) // common
        denominator *= SCALE // common
        if numerator < denominator:
            indices.append(i)
        else:
            numerator = denominator = 1
    return indices


def _drawdowns(lead, candidate):
    """Two drifting $225 sleeves plus idle $50. Both sleeves follow lead in the control."""
    a = b = Decimal(225)
    control_peak = mixed_peak = Decimal(500)
    control_dd = mixed_dd = Decimal(0)
    for x, y in zip(lead, candidate, strict=True):
        a *= Decimal(SCALE + x) / SCALE
        b *= Decimal(SCALE + y) / SCALE
        control, mixed = 2*a + 50, a + b + 50
        control_peak = max(control_peak, control)
        mixed_peak = max(mixed_peak, mixed)
        control_dd = max(control_dd, (control_peak - control) / control_peak)
        mixed_dd = max(mixed_dd, (mixed_peak - mixed) / mixed_peak)
    return dict(control=float(control_dd), mixed=float(mixed_dd), delta=float(mixed_dd - control_dd))


def _moments(values):
    """Daily sample Sharpe and normalized population moments for probabilistic Sharpe."""
    n = len(values)
    total = sum(values)
    centered = [n*x - total for x in values]
    ss = sum(x*x for x in centered)
    if not ss:
        return None
    sr = total * sqrt((n-1) / ss)
    skew = sqrt(n) * sum(x**3 for x in centered) / ss**1.5
    kurtosis = n * sum(x**4 for x in centered) / ss**2
    return sr, skew, kurtosis


def _hurdle(moments, days, trials):
    if days < 2:
        return None
    if trials == 1:
        return 0.0
    sharpes = [row[0] for row in moments if row is not None]
    sigma = max(stdev(sharpes) if len(sharpes) > 1 else 0.0, 1 / sqrt(days-1))
    # Lower-tail symmetry avoids subtracting tiny probabilities from one.
    return -sigma * ((1-GAMMA) * NORMAL.inv_cdf(1/trials) + GAMMA * NORMAL.inv_cdf(1/(e*trials)))


def _dsr(moments, days, hurdle):
    if moments is None or hurdle is None:
        return None
    sr, skew, kurtosis = moments
    variance = 1 - skew*sr + (kurtosis-1)*sr**2/4
    if variance <= 0:
        return None
    return NORMAL.cdf((sr-hurdle) * sqrt((days-1)/variance))


def _score(lead, candidate, underwater, moments, hurdle):
    full = _correlations(lead, candidate)
    crisis = _correlations([lead[i] for i in underwater], [candidate[i] for i in underwater])
    dsr = _dsr(moments, len(lead), hurdle)
    disposition = ELIGIBLE
    if not full["passes"] or not crisis["passes"]:
        disposition = CORRELATED
    elif dsr is None or dsr < MIN_DSR:
        disposition = WEAK
    return dict(disposition=disposition, full=full, drawdown=crisis, drawdown_days=len(underwater),
                max_drawdown=_drawdowns(lead, candidate), daily_sharpe=moments[0] if moments else None, dsr=dsr)


def evaluate(packet):
    """Validate the entire frozen batch before scoring. Invalid inputs raise ValueError."""
    required = {"lead", "candidates", "trials"}
    if type(packet) is not dict or packet.keys() not in (required, required | {"batch_width"}):
        raise ValueError("invalid request")
    candidates, trials = packet["candidates"], packet["trials"]
    if type(candidates) is not dict or not candidates or any(
            type(key) is not str or not re.fullmatch(r"[A-Za-z0-9_.-]{1,128}", key) for key in candidates):
        raise ValueError("expected named candidates")
    width = packet.get("batch_width", len(candidates))
    if type(width) is not int or type(trials) is not int or not len(candidates) <= width <= trials < 2**63:
        raise ValueError("inconsistent trial counts")
    with localcontext(Context(prec=64)):
        days, lead = _series(packet["lead"])
        series = {name: _series(candidates[name], days)[1] for name in sorted(candidates)}
        result = dict(schema=SCHEMA, trials=trials, batch_width=width, days=len(days),
                      start=days[0].isoformat(), end=days[-1].isoformat(), candidates={})
        if width > MAX_BATCH or len(series) > MAX_SERIES:
            return dict(result, disposition="REJECT_BATCH_TOO_WIDE")
        underwater = _underwater(lead)
        moments = {name: _moments(xs) for name, xs in series.items()}
        hurdle = _hurdle(moments.values(), len(days), trials)
        scores = {name: _score(lead, xs, underwater, moments[name], hurdle)
                  for name, xs in series.items()}
        outcomes = {row["disposition"] for row in scores.values()}
        disposition = CORRELATED if CORRELATED in outcomes else WEAK if WEAK in outcomes else ELIGIBLE
        return dict(result, candidates=scores, disposition=disposition, daily_dsr_hurdle=hurdle,
                    minimum_dsr=MIN_DSR)


def _unique(pairs):
    obj = dict(pairs)
    if len(obj) != len(pairs):
        raise ValueError("duplicate JSON key")
    return obj


def main():
    try:
        if len(sys.argv) != 1:
            raise ValueError("expected stdin only")
        packet = json.loads(sys.stdin.buffer.read().decode("utf-8"), object_pairs_hook=_unique,
                            parse_float=Decimal)
        output = json.dumps(evaluate(packet), sort_keys=True, separators=(",", ":"), allow_nan=False)
    except (ValueError, InvalidOperation, OverflowError, RecursionError):
        print("invalid orthogonal gate input", file=sys.stderr)
        return 2
    print(output)
    return 0


if __name__ == "__main__":
    sys.exit(main())
