---
ticket: FLEET-784
issue: https://github.com/Zkrausman/Gelt/issues/581
base: 37e5ac492e3e34a746d0d2a82cbf255025fa794e
scope: Synthetic Small500 multi-sleeve isolation verifier
tier3_locked: true
holdout_accessed: false
---

# Multi-sleeve isolation at a completed bar

Run `gelt-lifecycle -verify-multi-sleeve` alone. The command runs a fixed
synthetic suite in memory and prints one JSON summary. It reads no policy,
fleet, credentials or journal and writes no state. A failed check returns
an error without a partial verification receipt. No external orders, market
data, spend or changes to trading authority are involved.

## Model and limits

`VerifyMultiSleeveIsolation(lifecycle.Small500(), steps)` opens a private
`PaperBook` through `lifecycle.Concentrated` and `PaperBook.Advance`.
Lead Barbell and Orthogonal Bench are synthetic identities. Both hold
BTC/USD to test overlapping ownership in one inventory. At an opening
mark of $90,000 each gets 0.0025 BTC ($225). The remaining $50 stays in
cash. The owner's separate 0.000207247 BTC contributes nothing to equity.

Each `SleeveBarStep` supplies one exact `BTCUSD` close and optional
`LeadReason` and `BenchReason` lifecycle signals. Empty means no new
breach. The CLI injects the four reason codes at the router boundary.
An integration test obtains them from the lifecycle evaluator using a
temporary synthetic checkpoint, including the ten-day slow CUSUM and
both signs of the five-day fast CUSUM.

- `ALPHA_DECAY`, `FAST_BREAK`, `DRAWDOWN_BREACH` and `SLIPPAGE_DRIFT`
  require `FLATTEN_TO_ZERO` by the end of that same completed bar.
  Units and weight must reach zero with entries halted and no outstanding
  intent. The healthy sleeve must match its prior record exactly.
- An independent ledger marks remaining units plus cash before either
  exit. Equity at or below $425 latches the account halt and requires
  all remaining sleeves to exit on that bar. Proceeds stay in cash.
  Subsequent marks cannot reallocate capital or clear the halt.
- Verify each intermediate BTC balance against the owner floor, then
  reconcile total inventory to that floor plus surviving units. Check
  cash, equity, per-sleeve proceeds and fill counts at each close.
  Probe `live_allocated` on both identities and require a Tier 3 refusal.
- Synthetic fills assume immediate full settlement at the mark with zero
  fees. Below the $10 venue minimum, the book halts the sleeve without
  creating a sell intent. Only for that outstanding flatten with no pending
  order or hold, the verifier transfers the marked value into synthetic
  cash through a private attribution adjustment. The JSON counts these
  separately as `attribution_only_exits`. They are never reported as fills.
  No venue minimum changes. This proves attribution under the stated
  assumptions and gives no assurance about broker execution or liquidity.

## Files and evidence

- `internal/router/multi_sleeve_isolation.go` implements the verifier,
  per-bar receipts and deterministic permutation suite.
- `internal/router/multi_sleeve_isolation_test.go` covers lifecycle inputs,
  repeated signals, the inclusive breaker, a one-billionth BTC shortfall,
  invalid evidence and suite counts.
- `cmd/gelt-lifecycle/main.go` wires the standalone flag.
  `cmd/gelt-lifecycle/multi_sleeve_test.go` checks deterministic JSON,
  incompatible arguments and output errors.
- `docs/specs/FLEET-784.md` records the model and evidence.

On Go 1.26.12 the focused suite ran 150 sequences in 120 ms without race
instrumentation. These comprised 128 staggered sequences, 16 simultaneous
pairs and six account shocks. Across 578 post-funding bars it recorded
128 isolated exits and 38 account trips. Both live probes were refused.
At $3,999 per BTC the two sleeves contributed $9.9975 each. The breaker
left $69.995 in synthetic cash and exactly the owner floor in BTC. The
two such shocks accounted for all four attribution-only exits.
The compiled CLI produced identical JSON twice. A Linux syscall trace
showed no network calls. Combining the flag with `-route-plan` exited 1.
