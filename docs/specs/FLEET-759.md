---
ticket: FLEET-759
title: Compare rolling debit and credit verticals under fee stress
base: dab1bb52142a26a110344f3d90e3d786781213c3
tier: 1
evidence: synthetic
qualification: NOT_QUALIFIED
tier3_locked: true
route: ROUTE_SHADOW_ONLY
options_live_unlock_usd: "2500.00"
---

## Offline comparison

```sh
gelt-shadow-fleet -op compare-options-strategies -dir "$SERIES" \
  -roots SPY,QQQ,IBIT -spots SPY=100,QQQ=100,IBIT=100 \
  -cash 250 -fee 0.65 -close-dte 14 -cooldown-sessions 1 \
  -contract-terms-file "$TERMS" -out "$PRIVATE/comparison.json"
```

`cmd/gelt-shadow-fleet/options_replay.go` dispatches to `options_compare.go`.
Use one to three keyed spots or a single `-root` and `-spot`. Supply
`-observed-at-file` for intraday observations. Both rolling calendars
apply, so the same captures must cover consecutive NYSE sessions **and**
consecutive UTC dates. A weekend or holiday gap fails the comparison.

`internal/options/compare_strategies.go` reruns each portfolio independently
at 1×, 2× and 3× the exact per-leg fee. Start each with positive cash up
to $250. Buy at ask and sell at bid. Close at 2–44 DTE or on the last
observation. Wait at least one full intervening session (default one).
Compare cycles by root, fees, net realized P&L, final equity and peak
commitment (debit or gross credit collateral including four fees).

A supplied [terms file](FLEET-725.md) must cover every quoted symbol
with multiplier and deliverable shares both "100" and adjusted false.
Missing or nonstandard rows invalidate the receipt. Without a file the
debit simulation remains available under `UNVERIFIED_CONTRACT_TERMS`.
Credit stays null because [rolling credit](FLEET-750.md) requires explicit
coverage. Indicative != OPRA. No qualification, account or order access.

Optional `-out` publishes the stdout JSON before printing it. Use a clean
absolute path in a private 0700 directory outside Git and the corpus.
Only a new file or a private prior comparison is accepted. The writer
stages, syncs and checks a single-link 0600 file before atomic rename.

## Synthetic evidence

- `internal/options/compare_strategies_test.go` checks exact natural
  prices, three-root allocation, cooldown, calendar refusals and a
  $102.60 credit commitment that fits only at 1× fees.
- `cmd/gelt-shadow-fleet/options_compare_test.go` checks CLI dispatch,
  receipt labels, invalid terms, atomic replacement, link refusals and
  preservation of the previous receipt on failure.
