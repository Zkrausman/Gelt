---
ticket: FLEET-552
scope: offline historical validation
status: implemented
---

# Validation protocol

Before scoring, fix Random(552), 800 rows × 12 independent Gaussian daily
returns (mean zero, sigma 0.005), row major. Pair with the identical matrix
plus 0.002 daily in column zero. Require PBO ≥ 0.35 and SPA > 0.10 under
noise, PBO ≤ 0.10 and SPA < 0.05 under drift. One realization per case.
Use S=8 contiguous balanced groups, mean daily return ranking (defined
even during cash-only subperiods), cash control, seed 552, 2,000 draws,
mean block 10. For each #519 asset use all six combined daily active rules
at taker25-slip5, paired against same-asset hold. Same settings, plus
standalone SMA versus hold. No strategy selection or parameter search.

## Implementation and evidence

The offline package under `research/stats/` contains shared validation in
`__init__.py`, `bootstrap.py`, `pbo.py`, `spa.py`, `tail.py`, the pinned
reader in `baseline.py` and `test_stats.py`. This spec and
[the baseline](../research/statistical-validation-baseline.md) complete
the scope. No new dependencies, broker paths, orders, service or promotion.

Run `python3 -m unittest discover -s research/stats`. The frozen noise
vector yielded PBO 33/70 and SPA 1160/2001. The planted case yielded
0/70 and 1/2001. For the execution gate each synthetic observation
is a separate one-day trade. Historical execution bounds come from
the turnover in FLEET-519. These deterministic checks of two cases do
not estimate test size or power. Tests also cover calendar alignment,
joint resampling, sample limits, undefined ratios and repeat JSON.

Both private input SHA-256 checks passed. The baseline command on CPython
3.14.4 produced full-precision JSON with SHA-256
`aafe74c6b34c79941dc21f9f8c0f44ed12a807fbe0eab18dfb5536cb6485f02c`
including the final newline. Published figures round for readability.
No exact curves or raw data are committed. Delivery checks and independent
review are recorded against the frozen commit in the draft PR.
