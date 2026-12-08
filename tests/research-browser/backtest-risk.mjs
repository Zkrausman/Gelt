// M21 browser acceptance: explicitly selected local M19/M20 JSON only.
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { createServer } from 'node:net';
import { mkdirSync, mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { setTimeout as delay } from 'node:timers/promises';
import { chromium } from '@playwright/test';

assert.deepEqual(process.argv.slice(2), ['--offline-test-only']);
assert.equal(process.env.NODE_ENV, 'test');
assert.equal(process.env.GELT_OFFLINE_BACKTEST_RISK, 'fixture-only');
assert.notEqual(process.getuid?.(), 0, 'sandboxed non-root browser required');
const browserPath = process.env.GELT_TEST_BROWSER_PATH;
assert.ok(browserPath, 'installed Chromium path required');
const root = fileURLToPath(new URL('../../', import.meta.url));
const temp = mkdtempSync(join(tmpdir(), 'gelt-backtest-risk-'));
const screenshotDir = process.env.GELT_BACKTEST_RISK_SCREENSHOTS && resolve(process.env.GELT_BACKTEST_RISK_SCREENSHOTS);
if (screenshotDir) mkdirSync(screenshotDir, { recursive: true });
const probe = createServer();
await new Promise((resolve, reject) => { probe.once('error', reject); probe.listen(0, '127.0.0.1', resolve); });
const port = probe.address().port;
await new Promise(resolve => probe.close(resolve));
const origin = `http://127.0.0.1:${port}`;
const env = { PATH: process.env.PATH ?? '', HOME: temp, NODE_ENV: 'production', NEXT_TELEMETRY_DISABLED: '1', TZ: 'UTC' };
const web = spawn(process.execPath, [join(root, 'v2/node_modules/next/dist/bin/next'), 'start', '--hostname', '127.0.0.1', '--port', String(port)], { cwd: join(root, 'v2/web'), env, stdio: ['ignore', 'pipe', 'pipe'] });
const webExited = new Promise(resolve => web.once('exit', resolve));
let logs = '', browser;
web.stdout.on('data', chunk => { logs = (logs + chunk).slice(-4000); });
web.stderr.on('data', chunk => { logs = (logs + chunk).slice(-4000); });

const coverage = { required_count: 2, available_count: 2, missing_items: [] };
const complete = value => ({ value, coverage });
const riskReport = {
  data_basis: 'caller_supplied_unverified',
  position_count: 2,
  net_greeks: {
    delta: { value: null, coverage: { required_count: 2, available_count: 1, missing_items: ['position-b'] } },
    gamma: complete(0.45), theta: complete(-0.15), vega: complete(0.8),
  },
  exposure: {
    gross_option_market_value_usd: complete(250), net_option_market_value_usd: complete(125),
    gross_delta_adjusted_exposure_usd: complete(9000), net_delta_adjusted_exposure_usd: complete(-4000),
    absolute_net_delta_adjusted_exposure_usd: complete(4000),
  },
  drawdown_pct: { value: null, coverage: { required_count: 2, available_count: 0, missing_items: ['current_equity_usd', 'peak_equity_usd'] } },
  limit_evaluations: [
    { metric: 'gross_option_market_value_usd', value: 250, limit: 300, status: 'within_limit', coverage },
    { metric: 'gross_delta_adjusted_exposure_usd', value: 9000, limit: 8000, status: 'exceeded', coverage },
    { metric: 'absolute_net_delta_adjusted_exposure_usd', value: 4000, limit: null, status: 'not_configured', coverage },
    { metric: 'drawdown_pct', value: null, limit: 5, status: 'unavailable', coverage: { required_count: 2, available_count: 0, missing_items: ['current_equity_usd', 'peak_equity_usd'] } },
  ],
};
const backtestResult = { TotalBars: 80, TotalTrades: 4, WinningTrades: 2, WinRate: 50, NetPnL: 125.5, ProfitFactor: 1.25, MaxDrawdownPct: 3.5 };

try {
  let ready = false;
  for (let i = 0; i < 100 && web.exitCode === null && web.signalCode === null; i++) {
    try { if ((await fetch(`${origin}/backtest-risk`, { signal: AbortSignal.timeout(1000) })).ok) { ready = true; break; } } catch { /* startup only */ }
    await delay(100);
  }
  assert.ok(ready, `Next startup failed: ${logs}`);
  browser = await chromium.launch({ executablePath: browserPath, chromiumSandbox: true, headless: true, env });
  const context = await browser.newContext({ viewport: { width: 1440, height: 1000 }, serviceWorkers: 'block' });
  const page = await context.newPage();
  const unexpected = [];
  await context.route('**/*', route => {
    const url = new URL(route.request().url());
    if (url.origin !== origin || url.pathname.startsWith('/api/')) { unexpected.push(url.pathname); return route.abort(); }
    return route.continue();
  });
  await page.goto(origin);
  await page.getByRole('link', { name: 'Backtest & Portfolio Risk', exact: true }).click();
  await page.getByRole('heading', { name: 'Backtest & Portfolio Greeks / Risk' }).waitFor();
  assert.equal(await page.getByText('No M19 result supplied. Backtest metrics are unavailable.', { exact: true }).isVisible(), true);
  assert.equal(await page.getByText('No M20 report supplied. Portfolio values and limit states are unavailable.', { exact: true }).isVisible(), true);
  assert.equal(await page.getByRole('link', { name: 'Backtest & Portfolio Risk', exact: true }).getAttribute('aria-current'), 'page');
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
  if (screenshotDir) await page.screenshot({ path: join(screenshotDir, 'desktop-empty.png'), fullPage: true });

  await page.getByLabel('Select M19 Result JSON (up to 1 MiB)').setInputFiles({ name: 'm19-result.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(backtestResult)) });
  await page.getByText('The M19 Result type contains no source, symbol, strategy, or date provenance; origin is unverified.', { exact: false }).waitFor();
  const backtest = page.getByRole('region', { name: 'Backtest result' });
  assert.equal(await backtest.getByText('50 %', { exact: true }).isVisible(), true);
  assert.equal(await backtest.getByText('125.5 price × quantity units', { exact: true }).isVisible(), true);
  assert.equal(await backtest.getByText('Currency is not recorded by M19 Result.', { exact: true }).isVisible(), true);
  assert.equal(await backtest.getByText('price × quantity units', { exact: true }).isVisible(), true);
  assert.equal(await backtest.getByText('M19 uses a fixed 10,000 price × quantity unit synthetic starting balance; currency is not recorded, and this is not M20 supplied-equity drawdown.', { exact: true }).isVisible(), true);

  await page.getByLabel('Select M20 risk report JSON (up to 16 MiB)').setInputFiles({ name: 'm20-risk-report.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(riskReport)) });
  await page.getByText('M20 data basis: caller_supplied_unverified. The supplied positions, chain values, and equity were not source-verified.', { exact: false }).waitFor();
  const portfolio = page.getByRole('region', { name: 'Portfolio Greeks & risk' });
  assert.equal(await portfolio.getByText('Unavailable', { exact: true }).count(), 3);
  assert.equal(await portfolio.getByText('Missing: position-b', { exact: true }).isVisible(), true);
  assert.equal(await portfolio.getByText('caller Greek units', { exact: false }).count(), 4);
  assert.equal(await portfolio.getByText('$250.00 USD', { exact: true }).isVisible(), true);
  assert.equal(await portfolio.getByText('Available for 0 of 2 required inputs.', { exact: false }).isVisible(), true);
  assert.equal(await portfolio.getByText('Above supplied limit', { exact: true }).isVisible(), true);
  assert.equal(await portfolio.getByText('Not configured', { exact: true }).isVisible(), true);
  assert.equal(await portfolio.getByText('$250.00 USD · threshold $300.00 USD', { exact: true }).isVisible(), true);
  assert.equal(await portfolio.getByText('Value unavailable · threshold 5 %', { exact: true }).isVisible(), true);
  assert.equal(await portfolio.getByText('no threshold supplied', { exact: false }).isVisible(), true);
  assert.equal(await portfolio.getByText('These recorded comparisons do not permit, block, recommend, or trigger any action.', { exact: true }).isVisible(), true);
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
  if (screenshotDir) await page.screenshot({ path: join(screenshotDir, 'desktop-loaded.png'), fullPage: true });

  await page.setViewportSize({ width: 375, height: 812 });
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, 'mobile document must not overflow horizontally');
  for (const label of ['Select M19 Result JSON (up to 1 MiB)', 'Select M20 risk report JSON (up to 16 MiB)']) {
    assert.equal(await page.getByLabel(label).evaluate(element => element.getBoundingClientRect().width > 0), true);
  }
  assert.equal(await page.getByRole('button', { name: 'Clear backtest file' }).evaluate(element => element.getBoundingClientRect().width > 0), true);
  if (screenshotDir) await page.screenshot({ path: join(screenshotDir, 'mobile-loaded.png'), fullPage: true });

  await page.getByLabel('Select M19 Result JSON (up to 1 MiB)').setInputFiles({ name: 'invalid.json', mimeType: 'application/json', buffer: Buffer.from('{"TotalBars":1,"TotalBars":2}') });
  await page.getByRole('alert').filter({ hasText: 'Report was not accepted.' }).waitFor();
  assert.equal(await page.getByText('125.5', { exact: true }).count(), 0, 'invalid replacement must not leave prior values visible');
  await page.getByRole('button', { name: 'Clear portfolio report' }).click();
  await page.getByText('No M20 report supplied. Portfolio values and limit states are unavailable.', { exact: true }).waitFor();
  assert.deepEqual(unexpected, [], 'no external, account, provider, or API requests');
  console.log('PASS M21 offline analytics browser: explicit file load, source provenance, units, missing-data coverage, informational limits, clear/error states, desktop/mobile layout, and no network/API calls');
} finally {
  await browser?.close();
  if (web.exitCode === null && web.signalCode === null) { web.kill('SIGTERM'); await Promise.race([webExited, delay(3000)]); }
  if (web.exitCode === null && web.signalCode === null) { web.kill('SIGKILL'); await webExited; }
  rmSync(temp, { recursive: true, force: true });
}
