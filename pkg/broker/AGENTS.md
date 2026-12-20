---
last_verified: 2026-12-19
---

# Alpaca Paper

- [Create Order](https://docs.alpaca.markets/us/reference/postorder)
- [Crypto Trading](https://docs.alpaca.markets/us/docs/crypto-trading-1)
- [Paper base URL](https://docs.alpaca.markets/us/docs/paper-trading)

- [alpaca-crypto-min] USD crypto pairs have a $10 minimum. Use 10 / USD asset price for minimum quantity, despite conflicting older examples.
- [alpaca-btc-fee] An observed buy of 0.000207901 BTC gross netted 0.000207381 BTC after a ~0.25% fee in BTC. Reconcile actual fees and available BTC before selling.
- [owner-btc-floor] Protect the owner's 0.000207247 BTC baseline. Never sell it.
- [http-raw-error] Persist HTTP status and sanitized error body for every non-2xx. Never echo secrets.

On any unexpected 4xx/5xx, read the linked official doc + raw error body before changing code.
