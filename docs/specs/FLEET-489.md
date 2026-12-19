---
type: Specification
title: FLEET-489 One-shot organization cost report
status: offline-candidate
trading_enabled: false
hardcap_proven: false
---

# Read the organization cost report

This optional Linux command reports only the signed USD amount observed
in the [OpenAI Costs response](https://developers.openai.com/api/reference/resources/admin/subresources/organization/subresources/usage/methods/costs/).
Published costs may lag. Empty rows and omitted dates do not establish
zero liability. A successful response cannot prove organization identity,
pricing, coverage, outstanding reservations, exclusion of other writers,
the durable $90 local cutoff or the $100 aggregate ceiling. The trading
flag describes this command only. It has no connection to admission,
reservations, inference, services, broker clients or other Gelt commands.

## Owner procedure

Build in a clean reviewed checkout with cached dependencies. Set OUT to
a private absolute directory outside the repository. Help is inert.

```sh
GOPROXY=off go build -tags=gelt_openai_costs -o "${OUT:?}/gelt-openai-costs" ./cmd/gelt-openai-costs
"$OUT/gelt-openai-costs" --help
```

Only the owner with separate read authorization may run this procedure.
First verify that the existing [organization Admin API key](https://help.openai.com/en/articles/10478918-reviewing-api-usage-and-costs)
is scoped to **Usage API Read only** for the intended organization.
Never use a broader credential. If that scope is unavailable or uncertain,
stop. The owner verifies permissions. The CLI checks syntax only, and
the prefix cannot establish scope. Use a private trusted Bash terminal.
Disable terminal recording and shell tracing. Do not paste a key into
chat, a command, a file or an environment variable. No key creation or
permission changes are part of this procedure. The isolated Python prompt
fails if no-echo input is unavailable. The reader accepts a private pipe,
refuses regular files and terminals, and never searches for a credential.
The local syntax policy requires the admin prefix followed by 24 to 503
ASCII letters, digits, underscores or hyphens, with at most one final LF.
It cannot establish that a syntactically acceptable key works.

```bash
(
  set -euo pipefail
  : "${OUT:?}"
  /usr/bin/env -i /usr/bin/python3 -I -B -c '
import getpass, sys, warnings
warnings.simplefilter("error", getpass.GetPassWarning)
sys.stdout.buffer.write(getpass.getpass("Existing admin key: ").encode("ascii"))
' | /usr/bin/env -i "$OUT/gelt-openai-costs" --read-mtd
)
```

Require exit 0 and exactly one JSON receipt. Keep the result private.
Exit 2 means usage or input refusal. Exit 1 means no usable report.
Do not retry automatically. No individual identifiers, page tokens,
headers, raw errors or response bodies belong in a report.

## Frozen behavior

- `cmd/gelt-openai-costs/main.go` samples the clock once for the query.
  Start is inclusive UTC month start, end is exclusive whole Unix seconds
  at sampling. An empty window fails. Each page repeats those same times,
  width 1d and limit 31. Only the escaped page cursor may change. No
  filters or grouping. The only request is GET to
  `https://api.openai.com/v1/organization/costs` with bearer authorization.
  The dedicated HTTP/1 transport uses system roots, TLS 1.2 or newer,
  no proxy, redirect handling, cookies, reuse, retries or compression.
  Requests have 10 seconds each, 30 seconds overall, 32 pages, 32 KiB
  response headers, 1 MiB per body and 4 MiB total. Cursor values must
  be fresh and contain 1 to 2048 visible ASCII characters.
- `report.go` requires explicit page, bucket and result objects with
  unique keys for the fields used by the report. UTC daily buckets must
  increase without overlap,
  with the current day clipped to end. Missing dates are allowed. Each
  bucket accepts zero or one result for the ungrouped query. Unused
  metadata at every level, including repeated display fields, organization
  labels, quantities and list amounts, is ignored and excluded from output.
  Unix seconds and numeric USD amounts govern.
  Signed numeric USD amounts use exact rationals, up to 64 bytes per
  JSON number and two exponent digits.
  The receipt gives the sampled window, full page receipt times in UTC,
  counts, currency and exact decimal string `reported_cost`. It always
  flags provider-only reporting, unknown coverage, disabled trading and
  unproven hard cap. A failure on any page discards the entire report.

## Offline verification

`main_test.go` injects a transport and clock at the CLI entry point.
`.github/workflows/ci.yml` adds only the tagged offline race test.
Run `go test -p 2 -race -tags=gelt_openai_costs ./cmd/gelt-openai-costs`.
Local ordinary and race tests passed (53 named tests and subtests),
including midnight pagination, negative and exponent adjustments, empty
coverage, malformed JSON, cursor cycles, interval conflicts, redirects,
status failures, timeout and partial results. Tagged vet, lint and build
passed. The compiled help path returned 0. Missing arguments, empty and
malformed input and non-pipe input returned 2 in a network-isolated
fixture. No real credential, API response or usage balance was verified.
The synthetic metadata regression reproduced a rejected HTTP 200 before
the compatibility change and passed afterward with the same exact amount.
Independent review and CI are recorded separately.

## Through-admission check for the offline Responses adapter

The Stage 2 observer has no paid client. The provider branch of
`pkg/ai/responses_boundary.go` still refuses before transport. A zero-model
run neither needs nor creates a cost reservation. The Costs command supplies
no inputs to this check.

For injected mock requests, `pkg/ai/gross_scope.go` and
`pkg/ai/budget_store.go` bind one synthetic writer scope and a complete
upper bound per UTC month to the same SQLite ledger as the dispatch permit.
Before reservation, subtract prior Gelt gross outside this ledger, settled
ledger usage, outstanding holds and the rounded worst-case request from
the smaller of $90 and ($100 less all other bounded liability). Other
liability includes settled, pending and possible concurrent spend for the
whole month. Reject any shortfall or unknown coverage. Repeat the check
when consuming the permit, counting the new reservation exactly once.
Only validated receipt settlement replaces a hold with actual usage.
Uncertain or month-crossing responses retain liability and block further
scoped dispatch across restart. Old local-only mock tests cannot downgrade
a bound ledger. No observer database migration is required.

`pkg/ai/gross_scope_test.go` exercises both boundaries within one microdollar,
competing IDs, changed coverage, durable consumption before mock I/O,
duplicate refusal, timeout and rollover. The focused tests and
`TestSessionAllowlistAndProviderDispatchHardGate` passed twice offline.
Operational coverage remains unproved. No enabled paid writer supplies a
reconciled opening gross balance and outstanding liabilities to this ledger.
The fixture's complete bound is synthetic and authorizes no paid request.
