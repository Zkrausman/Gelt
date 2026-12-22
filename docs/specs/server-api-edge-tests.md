---
ticket: FLEET-619
base: eeb42fc2f5c773523e00f4da35dae1e6a4a09dac
scope: feature method guards and offline HTTP tests
activation: false
---

# Server API boundaries

The original review found that feature queries lacked a method restriction.
The approved correction in `pkg/server/server.go` limits `handleFeatures` and
`handleFeatureQuery` to GET and HEAD before registry initialization or dispatch.
The only other changes are `pkg/server/edge_test.go` and this note.

The tests call the handlers in process with recorders, a synthetic feature
provider and temporary
report files. They start no listeners and use no external data.

- Unknown console routes, missing strategy IDs and unsupported report suffixes
  return a fixed 404. The replay handler uses its configured fixture even with
  inert query metadata. Invalid content and a file one byte over 4 MiB yield
  fixed 422 and 413 messages without source text or local paths.
- State, strategy and replay requests reject POST, PUT and DELETE with 405
  and `Allow: GET`. This assertion covers those GET-only handlers.
- The list, keyed list and direct feature query accept GET and HEAD. Tests
  check the JSON content type and success status for both, and GET payloads.
  In-process recorders do not perform HTTP transport suppression of HEAD bodies.
  POST, PUT, DELETE, PATCH and OPTIONS return 405 with `Allow: GET, HEAD`
  and a fixed message before the registry is initialized.
- Feature queries default to 30 days on integer overflow, nonnumeric input or
  negative days. The handler ignores `symbol` and `limit`. Without a key or
  configured symbol it returns 400 and a fixed configuration message.
- The state response uses quoted decimals for 50/3 (16.67), cash above the
  exact integer range of binary64, tiny quantities and drawdowns, and explicit
  zero realized profit. An unconfigured lifecycle remains JSON null.

## Verification

```sh
go test -p 2 -count=1 -run '^TestEdge' -json ./pkg/server
go test -p 2 -race -count=1 -skip '^TestCobaltOpsStream$' ./pkg/server/...
go test -count=1 ./test/archcheck/...
```

The existing `TestCobaltOpsStream` starts a loopback server. The local race
run excludes that test to keep verification in process. The unfiltered
`go test -p 2 -race -count=1 ./pkg/server/...` remains unverified locally.
The repository CI workflow runs `go test -v -race ./...` without this exclusion.

All three listed local checks passed. The focused run counted 6 tests and
44 subtests (including three route groups). Architecture findings were unchanged
at M1=0, W=0, 17=0, M2=5
and L=1, with 12 existing islands and zero additions.
