---
ticket: FLEET-510
scope: Linux offline FLEET-497 Go integration smoke
status: synthetic
activation: false
---

# Replay the five engine slices

From the checkout root run `go run ./cmd/gelt-books-fixture --smoke`.
Success prints one JSON receipt after two byte-identical replays. A held
seam exits nonzero. Extract the nested `Final` object for the existing
read-only M36 file viewer. The full envelope is for inspection only.

## Inputs and limits

- In `cmd/gelt-books-fixture/`, `main_linux.go` dispatches the mode.
  `qualification_linux.go` compiles the cited btc-native.json revision 2
  with FLEET-498. FLEET-499 uses a frozen plan and 27 invented hourly
  bars in December 2025. The native wire shape exercises contract mechanics
  only. There is no historical, hosted, rights or performance evidence.
  Optional metadata is tolerated. Admission rules remain unchanged.
- `allocation_linux.go` accepts proof for B from the new mode. The SHA-256
  of the complete qualification JSON binds the config, plan, tape and
  causal fill to B's approval and policy. FLEET-500 trusts the caller's
  attestation. Only this fixture adapter checks the upstream receipt.
  A is fixed BRK150 with an explicit invented comparator attestation.
- `smoke_linux.go` runs January 2026 synthetic decisions and settlements
  in disposable journals. FLEET-508 decimals convert exactly to the books'
  microdollars and billionths of BTC. Both reserve $20 under a $40 cap.
  Separate runs probe Stop with both eligible, one billionth below the
  0.000207247 BTC floor, and a grant request for paused A.
- FLEET-501 promotes both. Pausing A retains its reserve. B consumes $20
  and closes twice. Even a $9.998999 first gain cannot advance beyond
  Paper. Drawdown of $2.001001 automatically pauses B before global Stop.
  FLEET-502 projections leave persisted state unchanged. Before exit the
  corresponding result is null. B finishes with $0.198 virtual and
  $7.997998 synthetic Paper realized. Hosted results remain null.
  No viewer interaction, provider, service or execution is required.

## Verification

`smoke_linux_test.go` exercises the pipeline, optional metadata, proof
identity, rejected FAIL and NOT_PROVED receipts, config and input pin
mismatches, and sub-unit rejection. Run `go test ./cmd/gelt-books-fixture -run TestSmoke -count=1`.
Two Linux Go 1.26.12 command runs produced identical stdout SHA-256
`69a43abf50ada46d949b249cd13a006b86f2956c998f87917100b279dc23af35`.
