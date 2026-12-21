"""Descriptive risk and trade P&L. Losses have positive CVaR sign."""

import math

from . import limitation, percentile, validate
from .bootstrap import interval, samples


def tail(returns):
    validate(returns)
    if reason := limitation(returns):
        return reason
    ordered = sorted(returns)
    n = len(returns)

    def cvar(percent):
        whole, fractional = divmod(n * percent, 100)
        return -(100 * math.fsum(ordered[:whole]) + fractional * ordered[whole]) / (n * percent)

    wealth = peak = 1.
    duration = 0
    spells = []
    for r in returns:
        wealth *= 1 + r
        if wealth < peak:
            duration += 1
        else:
            peak = wealth
            if duration:
                spells.append(duration)
                duration = 0
    if duration:
        spells.append(duration)
    spells.sort()
    spells = spells or [0]
    mean = math.fsum(returns) / n
    sigma = math.sqrt(math.fsum((v - mean)**2 for v in returns) / n)
    z = [(v - mean) / sigma for v in returns]
    return dict(cvar95=cvar(5), cvar99=cvar(1),
                duration_days=dict(p50=percentile(spells, .5), p90=percentile(spells, .9),
                                   max=spells[-1]),
                skewness=math.fsum(x**3 for x in z) / n,
                excess_kurtosis=math.fsum(x**4 for x in z) / n - 3)


def trades(pnl, *, seed=552, mean_block_len=1, n_boot=2000):
    """Ordered realized net P&Ls. Default to independent trade resampling."""
    validate(pnl, returns=False)
    if reason := limitation(pnl, 15):
        return reason
    gain = math.fsum(v for v in pnl if v > 0)
    loss = -math.fsum(v for v in pnl if v < 0)
    n = len(pnl)
    draws = [math.fsum(pnl[i] for i in indices) / n
             for indices in samples(n, seed=seed, mean_block_len=mean_block_len, n_boot=n_boot)]
    return dict(profit_factor=gain / loss if loss else None,
                expectancy=interval(math.fsum(pnl) / n, draws))
