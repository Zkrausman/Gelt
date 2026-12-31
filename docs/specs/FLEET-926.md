---
ticket: FLEET-926
issue: 855
base: 2d93e3dbce2a9e01d395097847897de90e1f7183
scope: M5 offline synthetic broker fee evidence
tier: 1
tier3_locked: true
options_live_unlock_usd: "2500.00"
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
live_allocated: "0.00"
holdout_accessed: false
---

# Reproduce the fee audit

Run these standalone commands with a local build of `gelt-lifecycle`.

```sh
gelt-lifecycle -seal-tier3-fee-audit > tier3-fee-audit.seal.json
gelt-lifecycle -verify-tier3-fee-audit tier3-fee-audit.seal.json
```

Generation uses fixed synthetic terms and prints one compact JSON object
with a final LF. Verification reads one regular file through the existing
256 KiB fixture reader and exits silently with code 0 on a match. Errors
exit 1. Neither command uses a broker, account, clock, credentials, network
or lifecycle state. Even at $2,500 the options lock and zero allocation
remain in force. A venue PASS describes only that synthetic comparison.

The schema is `gelt.synthetic.tier3_fee_audit.seal.v1`. The last field
`sha256` is lowercase hex over the compact UTF-8 object before adding that
field, including its closing brace and excluding the LF. Verification
rebuilds all evidence and compares the complete bytes, allowing just the
optional final LF. Missing, reordered, repeated or additional fields, altered
locks, edited arithmetic and replacement digests all fail. The digest
identifies a reproducible calculation. It provides no broker attestation.

## Fixed comparisons

For maker and taker independently, FLEET-904 checks $10 crypto and $1 ETF
boundary exits. Current crypto fees of 12 and 27 bps become 10 and 25 bps
per side respectively. Crypto spread costs 2 bps per side. ETF commission
is zero with 1 bp spread per side. Minimums equal the boundary orders and
settlement remains zero and one business day respectively. Both comparisons
require the $50 reserve, $425 breaker and 0.000207247 BTC floor.

At each $500 step from $500 through $2,500, each hypothetical sleeve is
45% of equity. This scales gross exposures for comparison only. For sleeve
value S and candidate crypto fee f in bps, unchanged-mark round-trip cost
is C = 2 × S × (f + 2 + 1) / 10,000. FLEET-904 prices fees and spread on
each gross exit. For equal gross moves the net return basis is therefore
S × (2 − (f + 2 + 1) / 10,000). Breakeven in bps is 10,000 × C divided
by that basis, or 260000/19987 for maker and 140000/4993 for taker.

The FLEET-875 fixed fee example uses one $105 debit package, four $0.65
contract charges and 20 bps full spread. Cost is $2.81 and the gross
breakeven move is 5620/21 bps. No options model or allocation is involved.
The seal compares each cost as bps of equity and gives the signed dollar
gap. Equal dollar cost occurs at equity of 281000/117 USD for maker or
70250/63 USD for taker. These thresholds say nothing about relative returns
or risk. Recurring values retain their exact fractions.

The independent FLEET-919 cash probe uses $50, 350 bps sweep, 450 bps
net T-Bill ETF yield and 10 bps per side. Under simple ACT/365 the ETF
minus sweep difference times 365 is 50 × (100 × days − 20 × 365) / 10,000
USD. Days 72, 73 and 74 give −0.5, 0 and +0.5 respectively. Sweep wins
ties. The probe never moves reserve cash.

## Files and evidence

- `pkg/risk/tier3_fee_seal.go` generates and verifies the seal.
- `pkg/risk/tier3_fee_seal_test.go` pins the calculations, digest, venue
  rejection and tampering controls, including freshly hashed false claims.
- `cmd/gelt-lifecycle/main.go` and `cmd/gelt-lifecycle/tier3_fee_seal_cmd.go`
  dispatch the standalone flags and bound file reads.
- `cmd/gelt-lifecycle/tier3_fee_seal_cmd_test.go` covers process exits,
  output failures, mixed flags and unsafe fixtures.
- `docs/specs/FLEET-926.md` records assumptions and reproduction.

An independent rational calculation produced 4,800 evidence bytes before
adding the digest and SHA-256
`7e221556d22c4c34ddf64981f7f8adf218090bf45fd36acd8868411294e02555`.
Run the committed checks from the repository root.

```sh
go test -race -p 2 ./pkg/risk/... ./cmd/gelt-lifecycle/...
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```
