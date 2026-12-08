---
type: Specification
title: Local UI verification with pinned Playwright CLI
status: implemented
timestamp: 2026-12-07T00:00:00Z
---

# Scope and safety boundary

Add a repo-local manual UI inspection workflow using an exact Playwright CLI
version, loopback-only services and synthetic or sanitized page data. Keep it
separate from the pinned automated `@playwright/test` harness. The standard
offline V2 app child processes preload a Node `net.Socket`/DNS guard as defense
in depth; this is not an OS-level egress control and does not constrain the
Playwright CLI or browser processes. Browser request inspection is post-hoc
evidence, not a network control. The workflow does not access accounts,
providers, broker endpoints or real positions, and does not change the V2
imported dependency boundary or enable Playwright MCP.

# Implemented behavior

- Pin `@playwright/cli` 0.1.25 alongside the existing `@playwright/test` 1.56.1
  in the isolated research-browser package and lockfile.
- Document local startup, accessible UI interaction, narrow viewport review,
  request and console inspection, screenshot inspection and cleanup in
  `.agents/skills/ui-verification/SKILL.md`.
- Index the skill and link it from the isolated browser package README.
- Fail V2 CI unless the invoked local CLI reports the exact version `0.1.25`
  after `npm ci`.

# Changed files

- `.agents/skills/index.md`
- `.agents/skills/ui-verification/SKILL.md`
- `.github/workflows/v2.yml`
- `docs/specs/Local-UI-Verification-Playwright-CLI.md`
- `tests/research-browser/README.md`
- `tests/research-browser/package.json`
- `tests/research-browser/package-lock.json`

# Verification evidence

Local package verification passed: `npm ci --ignore-scripts --no-audit --no-fund`
installed the lockfile, `playwright-cli --version` returned `0.1.25`, and the
package listing showed `@playwright/test` 1.56.1 unchanged.

The interactive smoke started the default offline app, opened
`/report-directory` on `127.0.0.1:3000`, loaded a synthetic zero-entry
shadow-status bundle, resized to 375 by 812 pixels, and visually inspected a
screenshot. All 29 observed browser requests were to the loopback app. Console
output included a favicon 404 and CSS preload warning; these are recorded
observations, not a clean-console result. The CLI session and local server were
closed after the check.

Repository checks passed: `go test ./...`, `go test -race ./...`,
`go build ./...`, `go vet ./...`, and `git diff --check`. A root-level `go build`
reported that there are no Go files in the module root; the module-wide
`go build ./...` passed.

Initial independent review found that CI printed but did not assert the CLI
version. The workflow now fails unless it equals `0.1.25`. Adversarial review
also prompted explicit wording that the app's Node socket/DNS guard is
defense-in-depth and does not constrain the browser process; browser request
inspection is post-hoc evidence. Fresh functional and adversarial delta reviews
reported no blocker or high findings. Final complete-diff review and exact-head
hosted CI are required before merge and are recorded on the pull request.
