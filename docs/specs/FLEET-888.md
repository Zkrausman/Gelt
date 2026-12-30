---
ticket: FLEET-888
issue: 782
base: 980ef350b233d6a180f326321d126293edda7e25
tier: 1
evidence: synthetic
tier3_locked: true
route: ROUTE_SHADOW_ONLY
options_live_unlock_usd: "2500.00"
signoff: UNSIGNED
activation: false
---

# Offline shadow replay

Run from the repository root on Linux with Go, Python 3 and the
[Stage 2 assembly prerequisites](FLEET-879.md). The test builds the local
commands once with Go module downloads disabled. One five-second deadline
then covers all four workflows, including synthetic input generation,
assembly, child processes, refusal cases and the final clean replay.
Compilation and the rest of the existing package suite are timed separately.

```sh
go test -race -p 2 -count=1 -v -run '^TestTier3BreakevenReplay$' ./test/shadow_e2e
```

## Matrix

| Workflow | Accepted synthetic evidence | Refusal checks |
| --- | --- | --- |
| Tier 3 fee audit | A $225 target rounds down to 22 synthetic $10 lots with $5 left. A $100 target at $15 per lot leaves $10. Pin maker and taker fees, spread, cost, net basis, breakeven and locked account limits. | An unlocked profile or minimum of $9.999999999999 fails. |
| Options calibration trend | Two indicative sessions contain IBIT calls at 17/14 DTE, QQQ puts at 28/25 and SPY calls at 45/42. Verify all nine cells per day, including exclusion of 13/10 DTE quotes and preservation of the $2,500 lock. | A changed quote under its original digest filename fails. |
| Vintage coverage | A standard 133741 five-BTC contract and CPI first print yield a single 2025-Q3 row with exact net share 0.125, CPI 300.1 and no materialized holdout. | Reject 133742 and a fabricated publication exactly at the exclusive cutoff. |
| Unsigned Packet 2 | Generate a disposable assembly with healthy PASS and adverse HOLD. Compare the verifier receipt to the exact manifest digest, revision, unsigned status and inactive locks. | Change one Markdown byte, an inventory digest, activation, Tier 3, an empty sensitive key or each of the seven review locks independently. |

The two fee paths use the identical $220 notional and $0.088 spread.
With the exit fee applied to the gain, maker breakeven is
10,000 × 0.528 / 219.78 = 24.024024024024 bp at display precision.
Taker breakeven is 10,000 × 1.188 / 219.45 = 54.135338345865 bp.

The first session's natural debit and close are $1.00 and $0.80.
The second session's debit rises to $1.10. The rolling minimum remains
$0.20 with its original debit and close. Both sessions are indicative
and unqualified. No market data is retrieved.

Each refusal requires exit 1, empty stdout and the expected diagnostic.
For review lock changes the test recomputes the outer digest so the check
also exercises policy consistency. After each control the original bytes
are restored. A final successful receipt must match the first byte for
byte. No fixture grants signoff, activation or trading authority.

## Files

- `test/shadow_e2e/tier3_breakeven_e2e_test.go` builds the commands, enforces the common deadline and checks fees, trend and vintage.
- `test/shadow_e2e/packet2_seal_e2e_test.go` runs the synthetic assembler and read-only seal verifier.
- `docs/specs/FLEET-888.md` records the matrix and verification results.

## Verification notes

On the recorded base, the focused replay passed in 3.739 seconds after
compilation (5.24 seconds including the nested build). All four workflows
and 12 seal refusal controls passed. The complete race run below passed
in 82.980 seconds for shadow_e2e and 4.059 seconds for archcheck.

On Go 1.26.12 the initial full package run inherited
`GOTMPDIR=$HOME/.cache/gotmp`. Two existing tests,
`TestCappedCorePaperRehearsal` and `TestOptionsCalibrationCLI`, rejected
fixtures below that hidden, group-writable directory. Moving fixtures to
the system temporary directory resolved the calibration failure. The
rehearsal still refused the group-writable intermediate directories
created by Go's testing package with this shell's 0002 umask. Keep the
disk cache for compilation and give test processes a private creation
mask and system temp path. This leaves existing permissions intact.

```sh
(umask 077 && go test -race -p 2 -count=1 -exec 'env -u GOTMPDIR' ./test/shadow_e2e/... ./test/archcheck/...)
```

The CI guard suite `python3 -B scripts/test_diff_guard.py` passed all
32 cases. The separate `python3 -B test/shadow_e2e/test_guard.py` failed
five of six cases. Its synthetic command list omits `gelt-barbell-paper`,
which the current guard requires for the head graph. The same five failures
reproduced with the unchanged guard and test exported directly from
`980ef350b233d6a180f326321d126293edda7e25`. Both files are outside this
ticket's scope and remain unchanged.
