"""Descriptive peak/trough/recovery receipts, inspired by Pyfolio Reloaded.

Independent exact implementation. Indices refer to observations, not days.
This module does not set thresholds, stop a replay or select a strategy.
"""
from dataclasses import dataclass
from fractions import Fraction


@dataclass(frozen=True)
class Episode:
    peak: int
    trough: int
    recovery: int | None
    depth: Fraction


def drawdown_episodes(nav):
    """Return chronological episodes. Equal highs recover, equal lows keep first.

    The last observation at a high is the start of the next decline. Only
    the final open episode may change when more observations arrive.
    """
    result = []
    high = low = None
    for i, value in enumerate(nav):
        if type(value) not in (int, Fraction) or value < 0 or (i == 0 and not value):
            raise ValueError("expected exact nonnegative NAV with positive initial equity")
        mark = Fraction(value)
        if high is None or mark >= high:
            if low != high:
                result.append(Episode(peak, trough, i, 1 - low/high))
            high = low = mark
            peak = trough = i
        elif mark < low:
            low, trough = mark, i
    if low != high:
        result.append(Episode(peak, trough, None, 1 - low/high))
    return tuple(result)
