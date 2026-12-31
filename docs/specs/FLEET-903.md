---
ticket: FLEET-903
issue: 810
base: cceb38b70e11178f23b398c6217b8b8bec866e45
tier: 1
evidence: synthetic
tier3_locked: true
shadow_only: true
options_live_unlock_usd: "2500.00"
live_allocated: "0.00"
route: ROUTE_SHADOW_ONLY
status: NOT_QUALIFIED
---

# Options capacity and barbell fee sensitivity

Run `gelt-execsim -op unlock-sensitivity` for one deterministic
`gelt.execsim.unlock_sensitivity.v1` JSON line. The fixture is built in.
The operation ignores stdin and rejects extra arguments. It reads no
files, dates, market data, holdout records, accounts or credentials and
makes no network calls. All prices and fees are invented. This comparison
measures costs at unchanged marks and makes no performance claim.

Each row compares two independent uses of the same USD account. Both set
aside $50 in cash. The baseline splits the balance equally between a
zero-commission ETF and BTC. The shadow alternative first sets aside the
cost of whole debit verticals and splits the remaining balance equally.
Unused options capacity stays in the barbell. Neither path spends the
owner's 0.000207247 BTC or counts it toward equity, fees or exit minimums.

## Synthetic evidence

The cap is 15% of starting equity. A vertical costs $1.24 per share
times 100 plus four $0.65 fees for two contracts at entry and exit.
Each whole package therefore requires $126.60. At $2,500 a third package
would require $379.80 against a $375 cap, even though its inclusion would
leave the combined premium alone at $372.

| Account | Cap | Shadow contracts per leg | Budget with fees | Unused cap | Barbell fees | With verticals, total fees |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| $500 | $75 | 0 | $0 | $75 | $1.12359375 | $1.12359375 |
| $1,000 | $150 | 1 | $126.60 | $23.40 | $2.37203125 | $4.655926875 |
| $2,500 | $375 | 2 | $253.20 | $121.80 | $6.11734375 | $10.685135 |
| $5,000 | $750 | 5 | $633 | $117 | $12.35953125 | $23.779009375 |

The $1,000 row shows hypothetical capacity below the threshold.
`live_options_usd` stays `"0.00"` in every row. The gate changes from
`LOCKED_BELOW_2500_USD` to `TIER3_LOCKED` at $2,500.00. No row qualifies
a strategy, changes runtime policy or grants trading authority.

Independent decimal arithmetic gives the table above. For crypto budget C,
the 25 bps entry fee leaves 0.9975 C in BTC value. A flat exit returns
0.9975² C in cash. Add the difference between C and that cash to $2.60
per vertical to get total fees. Account drag in bps is total fees times
10,000 divided by starting equity. Financial values use exact decimal
strings with no intermediate rounding.

At the synthetic $50,000 mark, $10 equals 0.0002 BTC. The separate probes
use the same minimum for all four accounts. $9.99 fails before any fee.
A $10 buy leaves $9.975 and a $10.02 buy leaves $9.99495, both dust.
A $10.03 buy leaves $10.004925 and clears the exit minimum. Only that
probe incurs an exit fee. The probes measure the venue minimum alone
and do not change strategy entry floors or simulate order submission.

## Files and verification

- `internal/execsim/unlock_sensitivity.go` implements the Layer 2 model
  using only the existing money package. `internal/execsim/unlock_sensitivity_test.go`
  checks fee conservation, owner segregation, cap and gate boundaries,
  minimums and all four budgets.
- `cmd/gelt-execsim/main.go` dispatches directly to
  `cmd/gelt-execsim/unlock_sensitivity_cmd.go`.
  `cmd/gelt-execsim/unlock_sensitivity_cmd_test.go` checks deterministic
  locked output, untouched stdin and rejected overrides.
- `docs/specs/FLEET-903.md` records the fixed assumptions and arithmetic.

The following checks belong to serialized verification.

```sh
go test -race -p 2 ./internal/execsim ./cmd/gelt-execsim ./test/archcheck
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```
