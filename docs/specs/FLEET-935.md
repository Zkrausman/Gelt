---
ticket: FLEET-935
issue: https://github.com/Zkrausman/Gelt/issues/878
base: ddf3e0ec3437227a06bd7ba32a0342f5fa66d373
scope: Tier 1 synthetic sweep and dividend drift
tier3_locked: true
route: ROUTE_SHADOW_ONLY
holdout_accessed: false
activation: false
---

# Audit cash carry and settlement

Run `gelt-execsim carry-drift FIXTURE.json` on one invented ledger. The
existing local fixture reader requires a regular single-link JSON file up
to 16 KiB. It rejects symlinks, hidden path components, traversal, URLs
and holdout names. The command also checks the absolute path for
`sealed-holdout-` case-insensitively. It reads no stdin, accounts, journals,
credentials or network feeds. It produces no orders or state changes.

## Example

```json
{
  "schema": "gelt.synthetic.carry_drift.v1",
  "synthetic": true,
  "tier3_locked": true,
  "as_of": "2027-02-03T00:00:00Z",
  "opening_settled_usd": "50",
  "spendable_usd": "0.01",
  "claims": [
    {"claim_id":"a","kind":"SWEEP","status":"pending","earned_at":"2027-01-31T20:00:00Z","expected_usd":"0.03","realized_usd":"0.03"},
    {"claim_id":"b","kind":"BIL","status":"posted","earned_at":"2027-02-01T00:00:00Z","posted_at":"2027-02-02T00:00:00Z","expected_usd":"0.10","realized_usd":"0.10"},
    {"claim_id":"c","kind":"SGOV","status":"pending","earned_at":"2027-02-01T00:00:00Z","expected_usd":"0.04"}
  ],
  "spends": [{"at":"2027-02-02T00:00:00Z","usd":"0.09","claim_id":"b"}]
}
```

The receipt shows $50.01 settled, $50 reserved, $0.01 spendable, $0.03
pending sweep and $0.04 pending dividend. The ledger starts before the
first event. Opening settled USD includes the reserve and excludes all
listed claims. Include a nonempty claims array and all spends in time
order, using an empty array when there are none. All event times are
UTC timestamps ending in Z with up to nine fractional digits, through
the inclusive as-of instant. All USD inputs are nonnegative plain decimal
strings with at most 18 digits on either side of the decimal point.

## Drift and funding rules

- Supply one SWEEP claim per observed UTC earning day. Expected USD is the
  fixture's APY-based benchmark. Realized USD is measured accrual, which
  can remain pending. A monthly payment can post several daily claims at
  one instant. Do not add a separate monthly credit. The audit groups
  supplied days by earning month, including partial months. It makes no
  inference about missing days or the underlying APY.
- Compute signed `bps_drift` as `10000 × (realized − expected) / expected`.
  A zero denominator yields null. Only this display value rounds to 12 places.
  `abs_usd_drift` is the exact absolute difference. Monthly comparisons
  use sums of USD amounts. A gain cannot mask a daily shortfall.
- BIL and SGOV claims require a positive expected gross dividend. Pending
  dividends omit realized USD. Posted dividends require realized net USD
  from zero through gross. The withholding delta sums gross less net for
  posted dividends only. The audit cannot establish a tax cause.
- Any exact daily shortfall or positive withholding gap sets `breach` on
  an otherwise valid JSON receipt. Invalid evidence exits nonzero without
  a receipt. Duplicate claim IDs across kinds, invalid timestamps, unknown
  or duplicate fields, nulls, unlocks and inconsistent amounts fail closed.
- Pending claims omit `posted_at`. Posted claims require a posting instant
  at or after earning. Each positive spend can optionally identify its
  funding claim. Match these amounts against their own posted credits
  before replaying unassigned spends against the remainder. Credits are
  available at the posting instant. Protect $50 at opening and after every
  spend. Closing spendable USD must equal settled USD less that reserve.

## Scope and evidence

- `internal/observer/carry_drift.go` implements exact drift and settlement.
- `internal/observer/carry_drift_test.go` checks daily and monthly totals,
  sub-cent gaps, chronological funding and duplicate claims.
- `cmd/gelt-execsim/main.go` dispatches the standalone subcommand.
- `cmd/gelt-execsim/carry_drift_cmd.go` decodes strict local fixtures.
- `cmd/gelt-execsim/carry_drift_cmd_test.go` covers deterministic JSON,
  shortfalls, withholding and invalid inputs including holdout names.
- `docs/specs/FLEET-935.md` records the contract and synthetic evidence.

The legacy `internal/observer/paper_drift.go` blob stays unchanged.
Both packages passed ordinary and race-enabled tests. A $0.005 miss
on $0.02 expected gave −2,500 bps for the day and −1,000 bps across
$0.05 expected in January. A spend one nanosecond before posting failed
even though the closing balance reconciled. Moving it to the posting
instant passed. A later credit could not cover reuse of an earlier claim.

```sh
go test -p 2 -count=1 ./internal/observer ./cmd/gelt-execsim
go test -race -p 2 -count=1 ./internal/observer ./cmd/gelt-execsim
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```
