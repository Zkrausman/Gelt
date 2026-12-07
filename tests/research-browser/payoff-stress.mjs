// M24 browser acceptance: explicitly selected local M22/M23 JSON only.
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
assert.equal(process.env.GELT_OFFLINE_PAYOFF_STRESS, 'fixture-only');
assert.notEqual(process.getuid?.(), 0, 'sandboxed non-root browser required');
const browserPath = process.env.GELT_TEST_BROWSER_PATH;
assert.ok(browserPath, 'installed Chromium path required');
const root = fileURLToPath(new URL('../../', import.meta.url));
const temp = mkdtempSync(join(tmpdir(), 'gelt-payoff-stress-'));
const screenshotDir = process.env.GELT_PAYOFF_STRESS_SCREENSHOTS && resolve(process.env.GELT_PAYOFF_STRESS_SCREENSHOTS);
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

const m22 = {
  NetModelValue: 12.5,
  NetGreeks: null,
  Expiration: {
    MaxProfit: { Value: 250, Unbounded: false },
    MaxLoss: { Value: 0, Unbounded: true },
    BreakEvenRegions: [
      { LowerSpot: 95, UpperSpot: 0, UpperUnbounded: true },
      { LowerSpot: 110, UpperSpot: 110, UpperUnbounded: false },
    ],
  },
};
const coverage = { required_count: 2, available_count: 2, missing_position_ids: [] };
const complete = {
  model_value_status: 'complete', net_model_value: 42.25,
  net_greeks: { delta: 0.75, gamma: -0.02, theta: -0.25, vega: 1.1, rho: 0.4 },
  value_coverage: coverage, greeks_coverage: coverage, issues: [],
};
const m23 = {
  data_basis: 'caller_supplied_unverified', underlying: 'FICT', as_of: '2026-12-07T15:00:00Z', reference_spot: 100, position_count: 2,
  iv_diagnostics: {
    skew: [{ expiration: '2027-03-07T15:00:00Z', option_type: 'call', distinct_strike_count: 1, minimum_iv: 0.2, median_iv: 0.2, maximum_iv: 0.2, slope_per_log_moneyness: null, status: 'insufficient_strikes' }],
    term_structure: { points: [{ expiration: '2027-03-07T15:00:00Z', days_to_expiration: 90, observation_count: 2, minimum_iv: 0.2, median_iv: 0.25, maximum_iv: 0.3 }], slope_per_year: null, status: 'insufficient_expirations' },
  },
  reference: { spot: 100, valuation: complete },
  scenarios: [
    { spot_multiplier: 1, volatility_shift: 0, decay_days: 0, spot: 100, net_value_change: 0, ...complete },
    {
      spot_multiplier: 1.1, volatility_shift: 0.1, decay_days: 30, spot: 100 * 1.1, net_value_change: null,
      model_value_status: 'unavailable', net_model_value: null, net_greeks: null,
      value_coverage: { required_count: 2, available_count: 1, missing_position_ids: ['position-b'] },
      greeks_coverage: { required_count: 2, available_count: 1, missing_position_ids: ['position-b'] },
      issues: [
        { position_id: 'position-b', metric: 'model_value', reason: 'volatility_outside_pricing_domain' },
        { position_id: 'position-b', metric: 'greeks', reason: 'volatility_outside_pricing_domain' },
      ],
    },
  ],
};

try {
  let ready = false;
  for (let i = 0; i < 100 && web.exitCode === null && web.signalCode === null; i++) {
    try { if ((await fetch(`${origin}/payoff-stress`, { signal: AbortSignal.timeout(1000) })).ok) { ready = true; break; } } catch { /* startup only */ }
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
  await page.getByRole('link', { name: 'Payoff & Stress Grid', exact: true }).click();
  await page.getByRole('heading', { name: 'Payoff & Stress-Test Grid' }).waitFor();
  assert.equal(await page.getByText('No M22 payoff output supplied. Profit, loss, break-even, model value, and Greeks are unavailable.', { exact: true }).isVisible(), true);
  assert.equal(await page.getByText('No M23 stress report supplied. Reference values, grid cells, diagnostics, and coverage are unavailable.', { exact: true }).isVisible(), true);
  assert.equal(await page.getByRole('link', { name: 'Payoff & Stress Grid', exact: true }).getAttribute('aria-current'), 'page');
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
  if (screenshotDir) await page.screenshot({ path: join(screenshotDir, 'desktop-empty.png'), fullPage: true });

  await page.getByLabel('Select M22 payoff or structure JSON (up to 1 MiB)').setInputFiles({ name: 'm22-structure.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(m22)) });
  await page.getByText('M22 payoff output includes no source, underlying, expiration, or market assumptions.', { exact: false }).waitFor();
  const payoff = page.getByRole('region', { name: 'Expiration payoff' });
  assert.equal(await payoff.getByText('Unbounded', { exact: true }).isVisible(), true);
  assert.equal(await payoff.getByText('Maximum profit', { exact: true }).isVisible(), true);
  assert.equal(await payoff.getByText('[95, unbounded)', { exact: true }).isVisible(), true);
  assert.equal(await payoff.getByText('Spot 110', { exact: true }).isVisible(), true);
  assert.equal(await payoff.getByText('12.5', { exact: false }).isVisible(), true);
  assert.equal(await payoff.getByText('M22 records Greeks as unavailable at exact expiration.', { exact: true }).count(), 5);

  await page.getByLabel('Select M23 stress report JSON (up to 8 MiB)').setInputFiles({ name: 'm23-stress-report.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(m23)) });
  await page.getByText('M23 data basis: caller_supplied_unverified.', { exact: false }).waitFor();
  await page.getByText('Net Greeks use caller quote units:', { exact: false }).waitFor();
  const stress = page.getByRole('region', { name: 'Stress scenario grid' });
  assert.equal(await page.getByText('Underlying label:', { exact: false }).isVisible(), true);
  assert.equal(await stress.getByText('1.1', { exact: true }).isVisible(), true);
  assert.equal(await stress.getByText('Missing: position-b', { exact: true }).isVisible(), true);
  assert.equal(await stress.getByRole('cell').filter({ hasText: 'volatility_outside_pricing_domain' }).isVisible(), true);
  assert.equal(await page.getByText('Unavailable', { exact: true }).count() >= 2, true);
  assert.equal(await page.getByText('Skew by expiry and option type', { exact: false }).isVisible(), true);
  assert.equal(await page.getByText('Term structure', { exact: false }).isVisible(), true);
  assert.equal(await page.getByText('caller quote × quantity × multiplier units', { exact: true }).count() >= 2, true);
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
  if (screenshotDir) await page.screenshot({ path: join(screenshotDir, 'desktop-loaded.png'), fullPage: true });

  await page.setViewportSize({ width: 375, height: 812 });
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, 'mobile document must not overflow horizontally');
  for (const label of ['Select M22 payoff or structure JSON (up to 1 MiB)', 'Select M23 stress report JSON (up to 8 MiB)']) {
    assert.equal(await page.getByLabel(label).evaluate(element => element.getBoundingClientRect().width > 0), true);
  }
  assert.equal(await page.getByRole('button', { name: 'Clear payoff file' }).evaluate(element => element.getBoundingClientRect().width > 0), true);
  assert.equal(await page.getByRole('button', { name: 'Clear stress report' }).evaluate(element => element.getBoundingClientRect().width > 0), true);
  if (screenshotDir) await page.screenshot({ path: join(screenshotDir, 'mobile-loaded.png'), fullPage: true });

  await page.getByLabel('Select M22 payoff or structure JSON (up to 1 MiB)').setInputFiles({ name: 'invalid.json', mimeType: 'application/json', buffer: Buffer.from('{"NetModelValue":0,"NetModelValue":1}') });
  await page.getByRole('alert').filter({ hasText: 'Report was not accepted.' }).waitFor();
  assert.equal(await payoff.getByText('12.5', { exact: true }).count(), 0, 'invalid replacement must clear prior payoff output');
  await page.getByRole('button', { name: 'Clear stress report' }).click();
  await page.getByText('No M23 stress report supplied. Reference values, grid cells, diagnostics, and coverage are unavailable.', { exact: true }).waitFor();
  assert.deepEqual(unexpected, [], 'no external, account, provider, or API requests');
  console.log('PASS M24 offline payoff/stress browser: explicit file load, source provenance, units, unbounded and missing values, scenario/diagnostic tables, error/clear states, desktop/mobile layout, and no network/API calls');
} finally {
  await browser?.close();
  if (web.exitCode === null && web.signalCode === null) { web.kill('SIGTERM'); await Promise.race([webExited, delay(3000)]); }
  if (web.exitCode === null && web.signalCode === null) { web.kill('SIGKILL'); await webExited; }
  rmSync(temp, { recursive: true, force: true });
}
