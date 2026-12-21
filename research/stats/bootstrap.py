"""Politis–Romano stationary bootstrap and percentile intervals."""

import math
import random

from . import limitation, percentile, validate


def samples(size, *, seed=552, mean_block_len=10, n_boot=2000):
    if not math.isfinite(mean_block_len) or mean_block_len < 1 or n_boot < 2:
        raise ValueError("invalid block length or replication count")
    rng = random.Random(seed)
    p = 1 / mean_block_len
    for _ in range(n_boot):
        i = rng.randrange(size)
        indices = [i]
        for _ in range(size - 1):
            i = rng.randrange(size) if rng.random() < p else (i + 1) % size
            indices.append(i)
        yield indices


def interval(point, replicates):
    # Never condition intervals on the subset of favorable, defined draws.
    if point is None or None in replicates:
        return point, None, None
    ordered = sorted(replicates)
    return point, percentile(ordered, .025), percentile(ordered, .975)


def _metrics(values):
    n = len(values)
    mean = math.fsum(values) / n
    wealth = peak = 1.
    squares = downside = worst = underwater = 0.
    for r in values:
        squares += (r - mean) ** 2
        if r < 0:
            downside += r * r
        wealth *= 1 + r
        if wealth > peak:
            peak = wealth
        dd = 1 - wealth / peak
        underwater += dd * dd
        if dd > worst:
            worst = dd
    annual = mean * math.sqrt(365)
    deviation = math.sqrt(squares / (n - 1)) if min(values) != max(values) else 0.
    return dict(net_return=wealth - 1,
                sharpe=annual / deviation if deviation else None,
                sortino=annual / math.sqrt(downside / n) if downside else None,
                calmar=(wealth ** (365 / n) - 1) / worst if worst else None,
                ulcer_index=math.sqrt(underwater / n), max_drawdown=worst)


def bootstrap(returns, *, seed=552, mean_block_len=10, n_boot=2000):
    """Return metric -> (estimate, lower, upper), or a limitation string."""
    validate(returns)
    if reason := limitation(returns):
        return reason
    points = _metrics(returns)
    draws = {name: [] for name in points}
    for indices in samples(len(returns), seed=seed, mean_block_len=mean_block_len, n_boot=n_boot):
        for name, value in _metrics([returns[i] for i in indices]).items():
            draws[name].append(value)
    return {name: interval(value, draws[name]) for name, value in points.items()}
