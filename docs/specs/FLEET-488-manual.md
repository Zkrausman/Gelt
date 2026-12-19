---
type: Specification
title: FLEET-488 manual BTC paper controls
status: offline-tested-candidate
automatic_execution: false
---

# Manual $1 BTC/USD paper controls

The Linux paper binary has an explicit `--manual-ui` mode. Its owner
redirects the existing owner-only regular file (0600) to stdin. It reads
only the two Alpaca credential fields as literal data. No URLs, shell
evaluation, inherited keys or browser credentials are accepted. The
listener binds only IPv4 loopback on port 8770. This is a single-user
local application. Do not proxy or expose it to other users.

The owner can choose Buy $1 BTC or Sell $1 BTC. Each click requests
exactly USD 1.00 notional before fees at market with immediate-or-cancel
time in force. There is no quantity, price, fallback, retry or automated
order. See [Alpaca crypto orders](https://docs.alpaca.markets/us/docs/crypto-trading)
and [the crypto time-in-force table](https://docs.alpaca.markets/us/docs/orders-at-alpaca).
A rejection does not resize the order. Execution and final proceeds depend
on the broker. The sale requires at least $1 of long BTC available at
the reported price, checked again on the server. Missing available
quantity disables selling. Display values round down to whole cents.

In `cmd/gelt-btc-paper`, `main_linux.go` selects the mode and
`state_linux.go` shares the private directory checks. The manual journal
is separate from both automated journals. `manual_linux.go` enforces
exact Host and POST Origin, per-launch CSRF protection, serialized
actions and single-use click tokens. It commits a unique client ID and
the exact request before one fixed Alpaca Paper POST. The pending
record survives restart. Refresh looks up the original client ID only
and reads positions. Ambiguous results, 404 and partial fills keep the
controls disabled pending confirmation. HTTP 403/422 responses, including duplicate
client IDs, remain unconfirmed. Only a matching terminal order retires
the pending record. No diagnostic or
manual action releases the earlier automated intent.

`manual.html` shows position, available value and the latest result
including filled BTC. `manual_linux_test.go` uses fake transport for
thresholds, payloads, duplicate refusal, missing response, cold recovery
and request guards. Desktop and narrow browser checks used a disposable
loopback server with only synthetic data. Buy and Sell each reached one
fake POST with no horizontal overflow or console warnings. No real key,
account, order, observer or service was used for verification.

```sh
go test -race -p 2 -tags gelt_btc_paper -run TestManual ./cmd/gelt-btc-paper
go build -tags gelt_btc_paper -o gelt-btc-paper ./cmd/gelt-btc-paper
```
