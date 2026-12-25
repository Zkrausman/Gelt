# Before proposing a hypothesis

Read [HYPOTHESIS_LEDGER.md](HYPOTHESIS_LEDGER.md) first. Compare the
economic rule, universe and timing with prior batches. Check `HISTORY`
and `historical()` in [intake_cards.py](../../research/agent_discover/intake_cards.py).
A rename, venue change or different budget does not create a new rule.
A missing primitive is a tooling gap, never evidence of profitability.

Use only authorized pinned Train+Val < 2025-09-11 UTC. Holdout stays
locked. Never list, stat, hash, open or rerun it, including through an
overlapping parent catalog. Cite existing reports for legacy results.
Keep experiments offline and distinguish synthetic checks from observations.

Use exact `fractions.Fraction` for returns, costs and thresholds. Round
only for display. Record windows, fees, maximum drawdown, breaker counts,
source paths and missing evidence. Preserve `NOT_QUALIFIED`,
`ROUTE_SHADOW_ONLY` and `tier3_locked: true`. No orders or activation.

For all future standard sleeve and barbell experiments, use declarative
JSON manifests with `cmd/gelt-qualify -barbell-manifest`. Do not add
bespoke simulator loops in research/campaigns/batchN_*.py.

Run synthetic checks from the repository root:

```sh
python3 -m unittest research.agent_discover.test_intake_cards research.campaigns.test_batch18_volcap_lowvol_plateau_trainval -v
```
