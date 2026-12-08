# Synthetic offline research Playwright acceptance

This separate test-only package pins `@playwright/test` 1.56.1 for its acceptance
runners and `@playwright/cli` 0.1.25 for local interactive inspection, without
changing the V2 imported dependency boundary. It drives the real built Next application, owner
bootstrap controls, protected research BFF and immutable research store. The
immutable 18-result Paper2Agent artifact is hash-pinned. Owner sessions, service
secrets and storage are disposable synthetic fixtures. No broker/worker process,
external authentication, market data or order execution is involved.

For manual UI inspection, use the repo-local CLI and the synthetic-only steps in
[the UI verification skill](../../.agents/skills/ui-verification/SKILL.md). The
CLI is not the `@playwright/test` API and does not enable Playwright MCP.

After the standard V2 build, on an ordinary non-root sandbox-capable host:

```sh
npm --prefix tests/research-browser ci --ignore-scripts --no-audit --no-fund
npm --prefix tests/research-browser exec -- playwright install chromium
NODE_ENV=test GELT_OFFLINE_RESEARCH=fixture-only \
  node tests/research-browser/run.mjs --offline-test-only
```

GELT_TEST_BROWSER_PATH may select an installed reputable Chromium/Edge binary.
GELT_RESEARCH_SCREENSHOTS selects the artifact directory; GELT_TEST_REPO_ROOT is
only for testing a separately assembled checkout. There is no production import,
flag or injection point. Production auth, ingress, Origin/Host/CSRF and startup
are unchanged. Chromium sandbox is explicitly enabled. Never use no-sandbox or
security-bypass flags to obtain a passing run.

Coverage: bootstrap through actual controls, unauthenticated safe state, real
list/detail and all 18 rows, desktop/narrow screenshots, no document overflow,
keyboard clear, reload and navigation clearing, invalid-CSRF denial, delayed real
response after Clear, repeated loads, actual process restart invalidating session,
retained artifact, actual disk tamper/re-read, and browser-clock UI expiry. Browser
clock advancement is not evidence of server-time expiry. Existing unit and HTTP
security tests remain mandatory. Existing CDP history acceptance is independent
and must not be renamed or removed.

Artifacts are clearly labeled SYNTHETIC, mask session inputs, record executed
checks and retain a pending-pixel-review status. Screenshots are evidence captures,
not approved visual regression baselines. Actual screenshots must be inspected at
desktop and narrow sizes before accepting a baseline. No update-all/approve-all
command exists. Full production trading E2E remains unavailable: production
OrderAdapter and order capabilities remain disabled.

Local cloud receipt: dependency install and syntax check passed; real Next/store
startup succeeded; Chromium sandbox launch was blocked by socket() Operation not
permitted. No browser interactions or visual checks are claimed locally. Hosted
browser execution, screenshot inspection and fresh final reviews remain required.

## Hosted sandbox selection

CI uses the exact preinstalled vendor browser selected and successfully exercised
by the sandboxed history gate earlier in the same job. Its executable, resolved
path and version are printed, then `GELT_TEST_BROWSER_PATH` is passed to this
runner. Playwright remains pinned and `chromiumSandbox: true` remains mandatory.
The first hosted bundled headless-shell launch failed before interactions because
that binary lacked a usable Ubuntu sandbox profile. That failure is retained; it
is not a visual pass. Do not disable AppArmor, namespaces, TLS checks or sandbox
flags to make an unsupported browser launch.

## M21 backtest and portfolio risk view

The M21 runner drives the public read-only `/backtest-risk` page with explicit
synthetic test files only. It checks M19/M20 provenance labels, metric units,
incomplete coverage, informational limits, clear/error states, desktop and
mobile layout, and rejects external/API requests. The product page starts
empty and reads selected report bytes in the browser tab; test fixture numbers
are never bundled into the application.

```sh
NODE_ENV=test GELT_OFFLINE_BACKTEST_RISK=fixture-only \
  node tests/research-browser/backtest-risk.mjs --offline-test-only
```

## M26 local saved report directory

The M26 runner pastes a local scanner bundle into the browser page. The Linux
CLI scanner opens every selected-directory component and recognized report file
without following symlinks. Browser acceptance loads all four strict schemas,
including the checked-in 20-page M25 mock report above 256 KiB, then checks
provenance, coverage, traversal rejection, narrow-screen scrolling, no browser
filesystem access, and no external or API requests. No fixture is uploaded or
read from a live account.

```sh
NODE_ENV=test GELT_OFFLINE_REPORT_DIRECTORY=fixture-only \
  node tests/research-browser/report-directory.mjs --offline-test-only
```
