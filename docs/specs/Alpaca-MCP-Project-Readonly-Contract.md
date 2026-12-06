---
type: Specification
title: Inert Gelt project-local paper MCP configuration contract
timestamp: 2026-12-05T00:00:00Z
status: offline-validated-disabled-candidate
execution_enabled: false
---

## Evidence and scope

M8 uses [Brain #300](https://github.com/Zkrausman/ai-brain/pull/300) and the
[qualified R1 reference at its merge revision](https://github.com/Zkrausman/ai-brain/blob/51c9dbad54ba3e05c9bae2cbfc43b6e049fca914/knowledge/wiki/alpaca-public-documentation.md).
The reviewed subset is documentation evidence, not a tested installation.
M3's [capability boundary](Alpaca-MCP-Configuration-Reference.md) and M7's
standalone Go reader remain separate.

The artifact is
`integrations/alpaca-mcp/project-readonly.toml.example`: an inert,
credential-free, disabled Codex project-layer candidate. It is deliberately
not a loaded `.codex/config.toml` and is not a global configuration.
No client registration, configuration application, installation, package
execution, trust/approval-policy modification, account access or tool call
is performed in this task.

## Verified public configuration and version evidence

Public sources checked December 5, 2026:

- [Alpaca Trading API MCP overview](https://docs.alpaca.markets/us/docs/trading-api-mcp)
  and [version 2.4.1 package description](https://pypi.org/project/alpaca-mcp-server/2.4.1/):
  v2 uses client-provided key/secret environment values and category
  filtering. Paper is documented as the default, and absent filtering is
  not a narrow scope. V2 interfaces are not drop-in compatible with v1.
- [Pinned 2.4.1 CLI](https://github.com/alpacahq/alpaca-mcp-server/blob/63cc4278d87b31f3ed4efcfaa55624095c6d7be8/src/alpaca_mcp_server/cli.py)
  and [server source](https://github.com/alpacahq/alpaca-mcp-server/blob/63cc4278d87b31f3ed4efcfaa55624095c6d7be8/src/alpaca_mcp_server/server.py):
  the CLI accepts an explicit environment-file option, loading it without
  overriding already-set environment values. The pinned server reads
  `ALPACA_API_KEY`, `ALPACA_SECRET_KEY`, the paper selector and category
  selection separately. It also reads an optional distinct market-data
  base setting, `DATA_API_URL`. Blank category input resolves to the
  unrestricted documented default, not a deny-all policy.
- [Pinned category registry](https://github.com/alpacahq/alpaca-mcp-server/blob/63cc4278d87b31f3ed4efcfaa55624095c6d7be8/src/alpaca_mcp_server/toolsets.py)
  and [tool-name registry](https://github.com/alpacahq/alpaca-mcp-server/blob/63cc4278d87b31f3ed4efcfaa55624095c6d7be8/src/alpaca_mcp_server/tool_registry.py):
  `get_option_chain` and `get_option_snapshot` correspond to market-data
  operations under the options-data category. Contract metadata belongs to
  assets, not that category. The server also registers documentation tools
  separately; category filtering is not a complete effective tool allowlist.
- [Version 1.0.0](https://pypi.org/project/alpaca-mcp-server/1.0.0/)
  and [version 1.0.13](https://pypi.org/project/alpaca-mcp-server/1.0.13/)
  package descriptions: both already list option observations; the latter
  documents the consolidated order identifier and retirement of its earlier
  name. Thus the order-name consolidation occurred within v1 and was not
  first introduced by v2. This is not an exhaustive rename history.
- [Codex configuration basics](https://learn.chatgpt.com/docs/config-file/config-basic),
  [configuration reference](https://learn.chatgpt.com/docs/config-file/config-reference)
  and [MCP guide](https://learn.chatgpt.com/docs/extend/mcp?surface=cli):
  trusted projects may define scoped overrides in project `.codex/config.toml`
  layers. User defaults are separate. More-specific project layers and
  explicit invocation overrides can take precedence; enforced requirements
  remain applicable. Named stdio server entries support environment-name
  forwarding, enabled/disabled state, tool allowlists and approval defaults.

The mutable publisher counts and the pinned version's category lists do
not establish an installed inventory. The documented `place_option_order`
is a separate trading capability excluded from this candidate. No order
instructions, schemas or payloads are supplied.

## Local offline declaration

The example pins the package string to 2.4.1 and declares a local stdio
server, explicitly disabled and not required. This is a version declaration,
not a hash-verified installed package or dependency lock.

- Only the two credential **names** appear as client-forwarded environment
  names; no key/secret value, placeholder credential, secret file or
  environment-file argument is present.
- Paper selection is explicitly the string `true`; reliance on an omitted
  default is rejected by the local contract.
- The vendor category declaration is exactly `options-data`; the client
  tool allowlist is narrower, comprising exactly the two documented
  read tools above. No assets, account, trading, watchlist or generic proxy
  class is selected.
- The data origin is fixed to the pinned server's documented HTTPS market
  data origin. Paper choice and the market-data origin are distinct;
  M2's `APCA_API_BASE_URL` library convention is not this MCP selector.
- Prompt approval, connection startup readiness, no parallel declaration,
  and disabled state are explicit. No per-tool approval override, arbitrary
  command, endpoint, additional server or other config policy is accepted.

The project-level file location is the documented target *scope*, not an
instruction to apply or enable this example. The example has no active
registration. The declared allowlist describes the desired client boundary,
not an independently verified server or broker authorization mechanism.

## Offline verification

`integrations/alpaca-mcp/test_project_contract.py` parses only the adjacent
example using Python's standard TOML parser; no MCP packages or external
dependencies are invoked. A strict typed tree comparison rejects unknown
fields, altered version/arguments, activation, missing or non-paper
selector, blank/broader categories, credential literals, extra forwarded
names, environment-file input, nonlocal transport, changed data origin,
broader or missing tool allowlist, order tool inclusion, automatically
approved calls, duplicate definitions and malformed/oversized inputs. The
error is a fixed string, not a rendering of the input. The tests never
read the real process environment or actual configuration files.

Reproduce from checkout root with Python 3.12:

```sh
python3.12 -m unittest discover -v -s integrations/alpaca-mcp -p 'test_project_contract.py'
```

Changed files are the inert example, its offline contract test and this
specification. Production code is unchanged.

## Remaining effective runtime checks

Before any future activation or provider request, separately authorized
review is required of the actual trusted-project scope and merged client
configuration, including higher-precedence overrides and unrelated global
servers; package/dependency identity; effective child environment and
credential provenance (including paper separation, endpoint and proxy
behavior); actual fresh tool discovery and tool-level permissions, including
negative proof that write/order capabilities are unavailable in the stated
scope; and provider/data entitlement and connectivity. The pinned server
accepts explicit environment-file input, so a file alone cannot establish
the final environment or override safety. This candidate does not validate
the installed client's launcher implementation, inherited environment or
tool enforcement.

M6 account observation and M7 provider connectivity remain unverified.
No runtime configuration, actual paper account, current tools or effective
permissions were observed, and no operational readiness or execution
authority is claimed.

Python 3.12.14: all four offline test methods, including the mutation and
malformed-input subtests, passed. Go 1.26.1 Linux race-enabled tests, vet
and compilation passed. Independent exact-head review and release gates
remain separate.
