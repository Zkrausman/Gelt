---
type: Reference
title: Gelt Alpaca MCP capability and paper configuration boundary
timestamp: 2026-12-05T00:00:00Z
status: offline-documentation-candidate
execution_enabled: false
---

# Alpaca MCP: documented capabilities versus Gelt authority

## Evidence and scope

This reference builds on the accepted [Brain #292](https://github.com/Zkrausman/ai-brain/pull/292)
[knowledge document at its merge revision](https://github.com/Zkrausman/ai-brain/blob/1981cd1fd32690d4f31fe1e536851ff3078695cc/knowledge/wiki/alpaca-public-documentation.md).
It is a documentation and synthetic-test candidate, not installation instructions
or a claim of connection, permissions, account status or service availability.

Publisher documentation checked December 5, 2026:

- [Trading API MCP overview](https://docs.alpaca.markets/us/docs/trading-api-mcp)
  (mutable; configuration, filtering, inventory).
- [MCP README, pinned revision 9daa38c](https://github.com/alpacahq/alpaca-mcp-server/blob/9daa38cc41d2327467b8dd83cceb06b457074cbc/README.md)
  (version compatibility).
- [Paper Trading](https://docs.alpaca.markets/us/docs/paper-trading)
  (mutable; simulation limitations and library endpoint convention).

## Documented capability boundary

The overview reports 65 tools, not an observed installation count. Its ten
inventory headings are not identical to its ten filtering categories. The
following are descriptive groups, not a Gelt allowlist.

| Documented capability group | Gelt disposition |
| --- | --- |
| Account and portfolio | Mixed inspection and modification; not implicitly read-only. |
| Orders and positions | Financial actions are outside this candidate. |
| Watchlists | Mixed reads and persistent changes; not implicitly read-only. |
| Assets, market information, stock/crypto/options/fixed-income observations, corporate events and news | Market-data documentation only; not broker execution truth or proof of entitlements. |

The pinned README describes MCP v2 as a rewrite with incompatible interfaces.
Do not infer installed tool names, schemas, enforcement or version from a
documentation count or category description. A category name does not certify
that every member is read-only. No Gelt MCP tools are enabled by this reference.

## Environment and configuration distinction

The MCP overview describes paper selection and tool-category filtering as
separate settings, with paper and unrestricted category exposure as publisher
defaults. Defaults are not evidence of an actual deployment and paper selection
does not exclude state-changing capabilities.

The separate Paper Trading page documents the library convention
`APCA_API_BASE_URL` and the HTTPS paper host. The MCP overview describes a
different setting, `ALPACA_PAPER_TRADE`, together with `ALPACA_TOOLSETS`;
the library URL variable is not established there as an MCP setting. These
configuration namespaces are not interchangeable. The publisher distinguishes
simulation from real execution; simulated observations cannot establish live
fill quality, market impact or costs.

### Offline Gelt validation

M2 ([PR #126](https://github.com/Zkrausman/Gelt/pull/126)) supplies a pure Go
endpoint normalizer. Its accepted explicit forms are the exact HTTPS paper
origin and that origin with a root slash or optional /v2 suffix (with or without
a final slash). It returns the unversioned origin. All other inputs fail
closed. Slash normalization is a local design decision, not an upstream MCP
contract.

The new synthetic regression tests establish that a missing or non-endpoint
argument cannot become valid by setting a synthetic paper flag or URL in the
test process. They verify that a contradictory paper flag cannot alter pure
URL syntax normalization, and that arbitrary input either normalizes to the
single approved origin or fails with a fixed, sanitized error. No assertion
treats a syntactically valid URL as a validated account or MCP configuration.

## Remaining integration gap

There is no integrated Go Alpaca environment loader or MCP client in this
candidate. M2 does not inspect effective process configuration, credentials,
server inventory, transport destinations or redirects, account separation,
entitlements or authorization. These would require independent evidence and
separate review; absent that evidence, capability and account status remain
unknown. No order or provider invocation, configuration deployment, or
permission change is authorized by this reference.

## Changed files and verification

- This source-attributed reference.
- `pkg/config/paper_url_assumptions_test.go`: pure regression and fuzz seeds;
  production code is unchanged.

Go 1.26.1 Linux verification: focused regressions and nine fuzz seeds, a
five-second two-worker fuzz run (377,832 executions), full race-enabled
Go tests, vet and compilation passed. Exact-head independent review and
release gates remain pending; documentation review is not runtime proof.
