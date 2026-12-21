"""Combinatorially symmetric cross-validation of mean daily returns."""

import math

from . import SHORT, columns, limitation


def pbo(matrix, S=8):
    """Fraction of splits whose training winner ranks at or below OOS median."""
    if type(S) is not int or S < 2 or S % 2:
        raise ValueError("S must be positive and even")
    series = columns(matrix)
    n = len(matrix)
    if n < max(160, S * 20) or len(series) < 2:
        return SHORT
    for values in series:
        if reason := limitation(values):
            return reason

    # Group totals preserve day weighting when S does not divide T.
    totals = [[math.fsum(x[i*n//S:(i+1)*n//S]) for i in range(S)] for x in series]

    def score(mask):
        return [math.fsum(v for i, v in enumerate(row) if mask >> i & 1)
                for row in totals]

    full = (1 << S) - 1
    losses = []
    for mask in range(1, full):
        if mask.bit_count() != S // 2:
            continue
        train, test = score(mask), score(full ^ mask)
        best = max(train)
        # Average tied winners. Midrank / (N+1) <= 0.5 iff logit <= 0.
        losers = [test.count(y) + 2 * sum(v < y for v in test) <= len(test)
                  for x, y in zip(train, test) if x == best]
        losses.append(sum(losers) / len(losers))
    return math.fsum(losses) / len(losses)
