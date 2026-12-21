"""Offline daily simple returns. Matrices have one aligned row per UTC day."""

import math

SHORT = "INSUFFICIENT_SAMPLES"
FLAT = "ZERO_VARIANCE"


def validate(values, *, returns=True):
    for x in values:
        if type(x) not in (float, int) or not math.isfinite(x) or (returns and x < -1):
            raise ValueError("expected finite observations in range")


def columns(matrix):
    if not matrix:
        return []
    width = len(matrix[0])
    for row in matrix:
        if not width or len(row) != width:
            raise ValueError("expected rectangular T x N matrix")
        validate(row)
    return list(zip(*matrix))


def limitation(values, minimum=160):
    if len(values) < minimum:
        return SHORT
    if min(values) == max(values):
        return FLAT


def percentile(ordered, q):
    pos = (len(ordered) - 1) * q
    i = int(pos)
    return ordered[i] + (ordered[math.ceil(pos)] - ordered[i]) * (pos - i)
