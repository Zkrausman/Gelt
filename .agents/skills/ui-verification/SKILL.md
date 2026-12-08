---
name: ui-verification
description: Inspect Gelt UI changes locally with the pinned Playwright CLI, loopback services, and synthetic or sanitized fixtures.
---

# Local UI verification

Use this skill for a focused, interactive browser check of a Gelt UI change.
The repository-local `tests/research-browser` package pins `@playwright/cli`
exactly at 0.1.25. Run its binary through npm; do not use `npx` to fetch a
floating package, install a global CLI, or add or enable Playwright MCP. This
workflow is separate from the existing `@playwright/test` acceptance runners.

## Boundaries

- Use the ordinary offline local app and loopback URLs only (`127.0.0.1` or
  `localhost`). Never enter account credentials, secrets, real positions, live
  provider data, or broker URLs.
- Keep the V2 runtime in its default offline mode. Its app child processes
  preload a Node `net.Socket`/DNS guard that denies non-loopback connections.
  This is defense in depth, not an OS-level egress control, and it does not
  constrain the Playwright CLI or browser processes. An
  `OFFLINE_EGRESS_DENIED` message ends the check; do not switch modes or work
  around it.
- Use synthetic or sanitized report contents. For saved-report pages, paste a
  fixture into the UI; do not point the page or CLI at user directories or
  files.
- Review the full browser request list after the check. It is a post-hoc view of
  browser requests, not an egress control; the default runtime guard covers the
  app child processes. If a browser request leaves loopback or reaches a
  provider/API route, stop the check and report the destination. Do not bypass
  the offline guard or alter browser, MCP, repository, or machine configuration.
- Record console errors and warnings in the result, including pre-existing
  messages. A browser check is not a substitute for the route-specific offline
  acceptance runners in `tests/research-browser/`.
- Keep screenshots and CLI session output in a temporary directory, inspect
  every screenshot visually, then close the named browser session and stop the
  local server.

## Example: saved-report page

From the repository root, start the standard offline V2 app in one terminal:

```sh
npm --prefix v2 run dev
```

In a second terminal, switch to a disposable working directory so CLI snapshots
and session state stay outside the checkout. Use a unique session name for each
check. Set `REPO_ROOT` to the absolute path of this checkout:

```sh
REPO_ROOT=/path/to/Gelt
mkdir -p /tmp/gelt-ui-review
cd /tmp/gelt-ui-review
npm --prefix "$REPO_ROOT/tests/research-browser" exec -- playwright-cli -s=gelt-ui open http://127.0.0.1:3000/report-directory --browser=chrome
npm --prefix "$REPO_ROOT/tests/research-browser" exec -- playwright-cli -s=gelt-ui snapshot
```

Confirm the expected page and controls in the snapshot. For a minimal synthetic
shadow-status check, paste the bundle below into the `Saved report bundle JSON`
field and submit it through the page's `Load local report bundle` button:

```json
{"schema_version":1,"reports":[{"file_name":"shadow-status.json","json":"{\"data_basis\":\"recorded_simulation_only\",\"entry_count\":0,\"open_count\":0,\"closed_count\":0,\"open_simulated_pnl_usd\":0,\"open_pnl_known_count\":0,\"closed_simulated_pnl_usd\":0,\"closed_pnl_known_count\":0}"}]}
```

Use accessible labels and roles, then check a narrow viewport, network activity,
console output, and a screenshot:

```sh
npm --prefix "$REPO_ROOT/tests/research-browser" exec -- playwright-cli -s=gelt-ui fill "getByLabel('Saved report bundle JSON')" '{"schema_version":1,"reports":[{"file_name":"shadow-status.json","json":"{\"data_basis\":\"recorded_simulation_only\",\"entry_count\":0,\"open_count\":0,\"closed_count\":0,\"open_simulated_pnl_usd\":0,\"open_pnl_known_count\":0,\"closed_simulated_pnl_usd\":0,\"closed_pnl_known_count\":0}"}]}'
npm --prefix "$REPO_ROOT/tests/research-browser" exec -- playwright-cli -s=gelt-ui click "getByRole('button', { name: 'Load local report bundle' })"
npm --prefix "$REPO_ROOT/tests/research-browser" exec -- playwright-cli -s=gelt-ui resize 375 812
npm --prefix "$REPO_ROOT/tests/research-browser" exec -- playwright-cli -s=gelt-ui snapshot
npm --prefix "$REPO_ROOT/tests/research-browser" exec -- playwright-cli -s=gelt-ui requests --all --static
npm --prefix "$REPO_ROOT/tests/research-browser" exec -- playwright-cli -s=gelt-ui console
npm --prefix "$REPO_ROOT/tests/research-browser" exec -- playwright-cli -s=gelt-ui screenshot --filename=/tmp/gelt-ui-review/saved-reports-mobile.png
```

Inspect the screenshot at its actual dimensions. Check that the loaded label and
fixture values are visible and the layout remains usable at the selected width.
Report every observed console error or warning and the request destinations.
Close the browser and stop the local server when finished:

```sh
npm --prefix "$REPO_ROOT/tests/research-browser" exec -- playwright-cli -s=gelt-ui close
```

Use the same method for other local pages, selecting only their existing
synthetic fixtures and reporting route-specific limitations. For full security,
schema, pagination, and overflow coverage, run the dedicated acceptance scripts
documented in `tests/research-browser/README.md`.
