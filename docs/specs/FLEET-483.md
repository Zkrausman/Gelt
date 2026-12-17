---
type: Specification
title: FLEET-483 Stage 1 cache-write settlement
created: 2026-12-17
status: implementation-candidate
dispatch_enabled: false
---

# FLEET-483 Stage 1 cache-write settlement

On base `eea78ab9e69fd643fb648b31840fd361f5eca8e2`, a completed
mock response with even zero cache writes stayed pending. The parser
required exactly one input detail. This change recognizes the documented
write counters under the existing [Stage 1 budget](Offline-OpenAI-Advisory-Budget-Boundary.md#exposure-and-recovery).

## Receipt rules

The [Responses schema](https://github.com/openai/openai-python/blob/1dbb35671be0d14db92653fd92b99014cc55e338/src/openai/types/responses/response_usage.py)
and [cache accounting guide](https://developers.openai.com/api/docs/guides/prompt-caching)
give the following contract, checked 2026-12-17.

- Keep legacy `cached_tokens` alone. When `cache_write_tokens` is
  present, require both counters to be nonnegative integer tokens.
  Writes must fit in the input remaining after cached reads.
- Only a response with a write count may include
  `cache_write_tokens_details`. If present, require an object containing
  exactly `ttl_30m_tokens` and `ttl_12h_tokens`, both nonnegative integers
  summing to the write count. Omission is allowed. Explicit null, partial
  splits, aliases, duplicates, extra fields and out-of-range values fail
  closed. Subtraction after bounds checks avoids overflowing sums.
- The [Sol short-context card](https://developers.openai.com/api/docs/models/gpt-6.2-sol)
  covers the highest write class at $5 per million before the existing
  multipliers. Keep [FLEET-477](FLEET-477.md)'s provisional 33 micro-USD
  for **every** input and 66 for every output including reasoning.
  Never discount reads or count writes twice. Persist the existing read
  count and gross exposure. No new field is needed for recovery.
- Above 272,000 input tokens the entire request reprices. Withhold
  settlement for either shape, preserve the hold and observed overrun,
  and keep the liability pause. The short-rate observation cannot certify
  the final charge. The 50,000 input and 4,096 output admission bounds,
  $2 hold, $90 local stop and $100 aggregate limit are unchanged.

Invalid evidence cannot issue a receipt or enable another attempt.
Existing overrun and unquantified-liability handling still apply.
The offline change grants no provider, key, ledger or trading authority.

## Implementation and verification

- `internal/aistage1/evidence.go` checks cache details on receipt and
  enforces the price band in the shared validity check used on recovery.
- `internal/aistage1/cache_usage_test.go` exercises the mock runner,
  disposable SQLite state and cold recovery. This report and the
  [budget specification](Offline-OpenAI-Advisory-Budget-Boundary.md)
  document the evidence and unchanged release boundaries.

The new tests first reproduced seven pending valid cache receipts and a
rejected short-band boundary case. Initial review found a matching
previously recorded long-context receipt could still settle on restart.
The regression reproduced that release of the hold. With the shared
check, recovery preserves the hold, observed overrun and pause with zero
attempts. Independent functional and adversarial reviewers cleared
corrected tree `89d502dd1a9fbd5b936c50183125925893dbaf08`.

On Linux amd64 with Go 1.26.12, `go test -race -p 2 -count=1 -v`
passed all 262 tests and subtests in `./internal/aistage1` and
`./cmd/gelt-ai-stage1`. Scoped vet, build, patch lint and diff checks
passed. Full repository CI and designated review are separate gates.
No provider response or billing behavior was verified live.
