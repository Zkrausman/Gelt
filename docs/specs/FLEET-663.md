---
ticket: FLEET-663
base: a569934cd141f6ad15031ba02a1a679c5a74a91c
scope: synthetic Linux chaos tests
tier3_locked: true
reserved_btc: "0.000207247"
paid_llm_usd: "0"
activation: false
---

# Small500 and v5.2 failure recovery

Only `test/chaos_soak/small500_chaos_test.go` and this spec change.
All writes go to disposable test directories. The suite uses invented
UTC days, bars and fill callbacks. It needs no credentials, network,
service, external account or new module. It grants no trading authority.

## Faults and assertions

1. **Gap with open positions.** PCG (663, 52) selects the interruption
   in two disjoint v5.2 spread books. Omit one required leg, then attempt
   to skip the missing day. Both attempts must fail with the entire
   verified FleetStore export unchanged. The spine requires a contiguous
   backfill before the batch can advance. Retry with overlap twice.
   Both books' exports must match uninterrupted replay byte for byte,
   including state, fills and exactly one receipt per strategy and bar.
   The forward simulator uses its fixed policy with $500 per book.
   The shared $500 account is exercised separately through the checked-in
   Small500 lifecycle policy and the router's simulated PaperBook.
2. **Partial and rejected fills.** An unresolved BTC buy keeps $225
   reserved. An ETH rejection acquires nothing. Terminal evidence settles
   0.51 BTC less a 0.01 BTC fee for $114.75. Selling 0.2 at $240 less
   $0.10 leaves $68.85 basis, $2 realized and $3.15 unrealized. Selling
   the last 0.3 at $250 less $0.10 ends at $508.05 cash. PaperBook exposes
   units, cash deltas, reserves and equity. The test checks them against
   independent exact basis and P&L identities using money.Decimal.
3. **Durable damage.** Break JSON, remove a complete committed receipt
   or invalidate its checkpoint hash. Each damaged lifecycle directory
   must refuse the next close without rewriting any original file.
   A separate healthy directory advances. Explicitly restoring the saved
   bytes must reproduce the control receipts, binding and snapshot without
   repeating alerts. For individual sleeve isolation, PCG (663, 3)
   generates prices and selects a committed state hash in a per-book
   replay ledger. Restart both books after 12 commits of a pinned 13-day
   tape. The damaged sleeve halts at its verified prefix and its ledger
   remains untouched. The healthy peer must append day 13 exactly once
   across restart and retry and match uninterrupted replay byte for byte.
   The shared checkpoint fails as a unit. No automatic repair is assumed.
4. **Clock skew.** Eligible evidence one second past the 24-hour freshness
   limit or one second in the future freezes promotion. After fresh
   allocation, a 30% drawdown on the same skewed clock immediately demotes
   the affected sleeve and leaves its peer allocated.
5. **Inclusive breaker.** Fund two $225 sleeves and keep $50 cash. Mark
   equity at $425 and one 10^-18 dollar increment on either side. At
   or below the threshold only exits may execute. Terminal fills must
   leave cash equal to equity and no assigned inventory. Three subsequent
   eligible closes must issue no new intents. Each close checks free cash,
   the exact owner BTC reserve in excess of assigned units and the locked
   lifecycle snapshot. An injected unlock must fail before any fill lookup.

## Offline evidence

Run `go test -p 2 -v ./test/chaos_soak/...` and
`go test -race -p 2 -count=1 ./test/chaos_soak/...` on Linux.
The separately built `gelt-shadow-fleet -mode live-forward -spine`
entry point consumed a finite synthetic two-book tape with a private state
directory and empty environment. A skipped day returned an error with
the current generation unchanged. Overlapping repair advanced it and
the repeated repair produced identical locked output. These checks cover
simulated closes only. They establish no venue behavior or live readiness.
