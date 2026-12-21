---
id: STAGE-2B-2-PURGE-V2-SPECS
title: Stage 2b-2 removal of v2/, 310 stale pre-FLEET specs, and consumed diff-approvals
status: complete
date: 2026-12-21
---

## Scope
Completes pre-authorized Decision #2 / Stage 2b dead-tree removal (git history is the archive). Zero changes to `go.mod`, live `gelt-brk150.service`, broker execution, or `research/paper2agent`.

## Removed
- `v2/` (629 files; superseded by `Terminal Cobalt`, `cmd/gelt-attended` CSS embedded locally in `#356`, `research/paper2agent` CI moved to `ci.yml` in `#356`)
- 310 non-`FLEET-*`/non-`Stage-*` historical specs in `docs/specs/` (retained all 56 active specs)
- `.github/diff-approvals` (all 199 SHA-pinned deletion approvals consumed across Stage 2b-1 and Stage 2b-2)

## Evidence
- `python3 scripts/diff_guard.py origin/master HEAD`: clean.
- `GOFLAGS=-buildvcs=false GOTMPDIR=$HOME/.cache/gotmp go build -p 2 ./...`: clean.
- Kept `cmd/*` (8 total): `gelt-attended`, `gelt-books-fixture`, `gelt-btc-paper`, `gelt-execsim`, `gelt-lifecycle`, `gelt-openai-costs`, `gelt-qualify`, `gelt-shadow-fleet`.
