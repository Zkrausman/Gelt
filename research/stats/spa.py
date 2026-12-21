"""One-sided family tests of positive expected candidate minus control."""

import math
import statistics

from . import FLAT, SHORT, columns, limitation, validate
from .bootstrap import samples


def spa(matrix, benchmark="cash", *, n_trades=None, seed=552, mean_block_len=10, n_boot=2000):
    """Hansen consistent SPA and White unstudentized Reality Check p-values.

    Supply hold as an aligned vector. Resample dates jointly across columns.
    n_trades is a lower bound on the minimum executed trade count across
    candidates, or one count per column. Unknown counts suppress inference.
    """
    series = columns(matrix)
    n = len(matrix)
    if benchmark == "cash":
        benchmark = [0.] * n
    if len(benchmark) != n:
        raise ValueError("benchmark length mismatch")
    validate(benchmark)
    if n < 160:
        return SHORT
    diffs = []
    for x in series:
        d = [v - b for v, b in zip(x, benchmark)]
        # A constant spread can differ by a few rounding units after subtraction.
        resolution = max(math.ulp(v) + math.ulp(b) for v, b in zip(x, benchmark))
        if limitation(x) or max(d) - min(d) <= resolution:
            return FLAT
        diffs.append(d)
    if type(n_trades) not in (int, list, tuple):
        return SHORT
    counts = [n_trades] * len(series) if type(n_trades) is int else n_trades
    if len(counts) != len(series) or any(type(c) is not int or c < 15 for c in counts):
        return SHORT
    means = [math.fsum(d) / n for d in diffs]
    draws = []
    for indices in samples(n, seed=seed, mean_block_len=mean_block_len, n_boot=n_boot):
        draws.append([math.fsum(d[i] for i in indices) / n - m
                      for d, m in zip(diffs, means)])

    # Bootstrap standard errors of means already include the 1/sqrt(T) factor.
    se = [statistics.stdev(col) for col in zip(*draws)]
    if not all(se):
        return FLAT
    z = [m / s for m, s in zip(means, se)]
    cutoff = -math.sqrt(2 * math.log(math.log(n)))
    shift = [t if t < cutoff else 0. for t in z]
    observed = max(0., max(z))
    raw = max(0., max(means))
    hansen = white = 0
    for row in draws:
        null = max(v / s + a for v, s, a in zip(row, se, shift))
        hansen += max(0., null) >= observed
        white += max(0., max(row)) >= raw
    return dict(spa=(1 + hansen) / (1 + n_boot), reality_check=(1 + white) / (1 + n_boot))
