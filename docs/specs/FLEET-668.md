---
ticket: FLEET-668
base: ebc42c51d27a75152cc2a33ccf8d96b1d0d50d53
scope: collector ancestor validation
tier3_locked: true
activation: false
---

# Empty ancestor marker

In `cmd/gelt-shadow-fleet/collect.go`, a present `.git` must be a real
directory opened relative to the checked parent without following links.
The descriptor must match the original inode. Only zero entries and EOF
from `ReadDir(1)` pass, with identity and change time rechecked by name.
This checks the marker during resolution. It cannot prevent later changes.
The dedicated export directory and forbidden path rules remain in force.

`cmd/gelt-shadow-fleet/collect_test.go` exercises the operator with a mock
transport and a temporary empty ancestor marker. Negative fixtures cover
HEAD, a worktree file, links, unreadable and replaced directories, and
forbidden components. No host marker, service, unit or real feed was used.

The mock operator reproduced the refusal before the fix. Afterward,
`go test -p 2 -count=1 -v ./cmd/gelt-shadow-fleet/...` passed.
Package race tests, vet, build and lint against the base passed.
Host activation remains unverified and owner-controlled.
