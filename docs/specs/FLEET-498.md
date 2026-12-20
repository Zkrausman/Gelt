---
ticket: FLEET-498
scope: offline research compiler
profile: crypto-rules/v1
---

# Deterministic research rules

Pass the bytes of `pkg/rules/testdata/btc.json` to a zero-value
`rules.Registry` via `Compile`. Keep that registry for the entire batch.
Revision pins are in memory only. Replay previously accepted packets to
reconstruct them. The cited paper motivates direction only. The
BTC/USD thresholds, horizon and invalidation are fixture choices.

- `pkg/rules/compiler.go` accepts a strict packet inside an extensible
  envelope. Display names and source notes belong outside the packet.
  The machine ID and positive revision identify one immutable config.
  SHA-256 covers compact Go JSON of the versioned config including evidence
  and UTC expiry. Expiry is a bound for downstream decisions, with no
  wall-clock dependency during compilation. Citation presence and structure
  are checked offline. Scientific merit and rights ownership are unverified.
- Use explicit CRYPTO, 24x7, non-intraday BUY entry and SELL exit.
  Each nonempty group compares the registered return with finite JSON
  numbers using dynamic operators. AND requires all, OR requires any.
  No scoring defaults, agent actions, model, broker or runtime binding.
- Revision 1 declares `synthetic-only`. Revision 2 in
  `pkg/rules/testdata/btc-native.json` declares `native-local-offline-only`.
  The caller asserts authorization to use already held native BTC/USD bars
  for local offline analysis only. This declaration proves no license and
  grants no trading, redistribution or acquisition rights. The fixture
  contains rules only. Changing rights requires a new revision.
- Missing citation, rights or bar timing yields RESEARCH_ONLY with a digest.
  Invalid rules and conflicting revisions yield REJECTED. Only ACCEPTED
  returns a config and pins a revision. No receipt grants trading authority.
- `pkg/rules/feature.go` exposes Feature.AsOf for local consumers.
  Supply N+1 consecutive completed hourly closes ending at the UTC hour
  at or before decision time. N ranges from 1 to 8760. Each observation
  must be known between bar end and decision inclusive. The feature is
  last close divided by first close minus one. Unavailable means abstain.

## Evidence

`go test -race ./pkg/rules -count=1` passed. `pkg/rules/compiler_test.go`
pins the fixture digest, replays annotations and revisions, checks strict
input failures and exercises missing or late observations.
