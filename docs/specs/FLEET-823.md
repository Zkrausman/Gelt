---
ticket: FLEET-823
issue: 653
scope: Preserve shorter caller deadlines in Paper snapshot reads
base: 3c2277005493b9acf395618017bc2de16dbf2452
tier3_locked: true
evidence: synthetic
---

# Preserve cancellation during authorization

The caller can observe its deadline through `Done()` before Go propagates
cancellation to a derived context. In `TestTransportRetryBounds`, authorization
waits for the caller's one-second deadline. With a redundant child context,
the post-authorization check could still see a nil error and reach the
in-process transport after the caller had expired.

In `cmd/gelt-barbell-paper/transport.go`, `fence.get` now uses the caller's
context directly when its deadline is at most 12 seconds away. With no
deadline or a later deadline, the method creates one 12-second timeout
before the retry loop and cancels it on return. All attempts share that budget.

The GET allowlist, Paper origin, authorization checks, headers, redirects,
TLS settings, retry policy and error handling are unchanged. The only other
changed file is this specification, `docs/specs/FLEET-823.md`.

## Verification

Use the existing synthetic RoundTripper and virtual clock in the unchanged
`cmd/gelt-barbell-paper/transport_test.go`. The deadline-during-authorization
case requires zero downstream calls. No broker access or credentials are needed.

```sh
go test -race -p 2 -count=50 -run TestTransportRetryBounds ./cmd/gelt-barbell-paper
go test -race -p 2 ./cmd/gelt-barbell-paper ./test/archcheck
go vet -p 2 ./cmd/gelt-barbell-paper
python3 scripts/diff_guard.py 3c2277005493b9acf395618017bc2de16dbf2452 HEAD
```

On Go 1.26.12 the focused race command passed all 50 repetitions in
1.077 seconds. The scoped race run passed both packages, and scoped vet
exited 0. These results cover the in-process fixtures only.
