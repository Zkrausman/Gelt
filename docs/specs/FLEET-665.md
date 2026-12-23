---
ticket: FLEET-665
base: 5edeebda0e521c283d617e27578c4a3fed37ce42
scope: offline Go dependency inversion
status: draft
tier3_locked: true
reserved_btc: "0.000207247"
activation: false
---

# Remove upward Go imports

The baseline includes FLEET-664. The same 15 edges reported at a569934
were present at the fetched base. Both counts include the two tagged
commands. No existing package changed layer, and the root set and island
ratchet are unchanged.

| TestArchitecture metric | Base | Candidate |
| --- | ---: | ---: |
| Upward imports | 15 | 0 |
| Unclassified packages | 0 | 0 |
| Reached / total excluding commands | 37 / 46 | 46 / 55 |
| Islands | 9 | 9 |
| New islands | 0 | 0 |
| M1 / M2 / W / 17 | 0 / 0 / 0 / 0 | 0 / 0 / 0 / 0 |
| L | 1 | 1 |

All nine added packages are reachable. The nine prior islands remain.
The pre-existing L finding is the order endpoint at
`cmd/gelt-btc-paper/market_linux.go:21`.

## Changed files and boundaries

| Consumer | Removed imports | Replacement |
| --- | --- | --- |
| internal/books | brk150, inventory, shadow | internal/btc owns close comparison and integer position shapes. internal/journallock and internal/simulation share locking and deterministic statistics with shadow. |
| internal/brk150/sampling | broker | internal/market owns the observation records and bounded checks. |
| internal/lifecycle | notify | internal/audit routes and redacts local events. Only notify supplies webhook delivery. |
| pkg/macro | robinhood | internal/quotes exposes configuration and read operations only. |
| pkg/plans | strategies, risk, notify | internal/catalog supplies the built-ins and YAML lookup. internal/guard follows the public breaker. internal/alerts dispatches swaps. |
| pkg/risk | notify | internal/alerts forwards violations to the existing dispatcher. |
| pkg/rules | strategies | The shared dynamic definition retains the compiler's distinct type and JSON behavior. |
| pkg/shadow | broker, notify, robinhood | Shared market records, alert sink and quote reader replace concrete adapters. |
| pkg/telemetry | thesis | TradeThesis and FormatSelfDoc live with the telemetry event. The journal retains its public alias. |

The public strategy constructors delegate to the same built-ins used by
plans. Keeping the entire default catalog together preserves YAML choices
and initialization failure behavior. Daily replay and dynamic execution
stay in pkg/strategies. The extracted options guard keeps exact ratios and
loss limits. The BTC floor remains 207247 billionths. Journal operations
keep the same lock filename, OS locking, callback errors and unlock order.
No order transport, Stop, expiry, reconciliation or activation policy changed.

The layer-four adapters register once on package initialization. The
books fixture, BTC Paper, lifecycle and qualify entry points explicitly
retain adapters previously linked through upward imports. No registration
reads credentials or invokes a provider. TestCommandAdapters checks each
command independently. A separate embedding binary must link pkg/notify for
delivery and pkg/robinhood for the default market reader. Without these,
alerts have no receiver and market reads return unavailable. No executable
in the eight-root graph lacks a required binding.

The archcheck file rules extend exact, risk and wire checks to the moved
sources. Tests cover public breaker replacement, BUY to HOLD, preservation
of SELL, the original shared lock path, audit saturation and quiet hours.
Registry initialization tests stay in pkg/strategies and call the shared
internal catalog initializer.
The complete path manifest is available with
`git diff --name-status 5edeebd HEAD`.

## Offline evidence

Go 1.26.12 ran with `GOFLAGS=-buildvcs=false`, disk GOTMPDIR, an isolated
home, disabled webhook resolution and the shared heavy-test lock. The
verbose architecture run reported `current=[] new=[]`. An independent
tagged Go import walk also found no inversions. No module pins changed.

The focused packages, full Go suite, full race suite, tagged BTC Paper
race tests and build passed on the production changes. The first child
fixture run rejected mismatched temp roots. Matching TMPDIR to GOTMPDIR
fixed it. With both on disk, TestResearchHandoff exceeded five seconds
(8.68 s). Full and race runs used `go test -p 2 -exec=/tmp/665exec`
with a local wrapper setting TMPDIR to /tmp only for shadow_e2e.test
before executing the unchanged binary and arguments. No threshold changed.

The lint gate uses golangci-lint v2.15.0 against the base. Three local
annotations explain the original deterministic simulation PRNG and
bit-preserving seed conversions. The test opens its lock under os.Root.
The local MCP loader retains the explicit caller-supplied settings path
with a line-specific G304 rationale.
The offline govulncheck database is the cached 2026-12-14 snapshot.
Current advisory coverage depends on hosted CI.

After vet flagged positional literals of the newly shared Position, the
inventory tests switched to field names with identical values. The base
advanced from 85017c4 to 5edeebd with only FLEET-669 tests, fixtures
and documentation. Both affected test packages were selected for a
fresh race run. This work uses synthetic evidence only and grants no
Paper, live, deployment, spending or launch approval.

On 5edeebd the graph, both focused packages including race, lint, vet,
build and cached govulncheck passed. One full repeat was interrupted
(exit 143). The retry passed on the reviewed tree.

## Independent review and corrections

A single blind Sol xhigh pass on d63fe22e01ef9b16ecde594b23d776423c6cc25d
identified two issues. A test importing only shadow reproduced a missing
synthetic MCP configuration. The local decoder now runs independently of
reader registration and both public entry points share it. The same
standalone test passes and is retained in internal/quotes/config_test.go.
The diff guard rejected the registry test relocation as a deletion because
its package declaration changed. The test now exercises the same helper
at the original path. No approval marker or gate changed. Final receipts
are tracked with the draft.
