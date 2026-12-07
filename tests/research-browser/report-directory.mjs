// M26 browser acceptance: local, read-only saved report directory only.
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { createServer } from 'node:net';
import { mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { setTimeout as delay } from 'node:timers/promises';
import { chromium } from '@playwright/test';

assert.deepEqual(process.argv.slice(2), ['--offline-test-only']);
assert.equal(process.env.NODE_ENV, 'test');
assert.equal(process.env.GELT_OFFLINE_REPORT_DIRECTORY, 'fixture-only');
assert.notEqual(process.getuid?.(), 0, 'sandboxed non-root browser required');
const browserPath = process.env.GELT_TEST_BROWSER_PATH;
assert.ok(browserPath, 'installed Chromium path required');
const root = fileURLToPath(new URL('../../', import.meta.url));
const temp = mkdtempSync(join(tmpdir(), 'gelt-report-directory-'));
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
  data_basis: 'caller_supplied_unverified', position_count: 2,
  net_greeks: {
    delta: { value: null, coverage: { required_count: 2, available_count: 1, missing_items: ['position-b'] } },
    gamma: complete(0.45), theta: complete(-0.15), vega: complete(0.8),
  },
  exposure: {
    gross_option_market_value_usd: complete(250), net_option_market_value_usd: complete(125),
    gross_delta_adjusted_exposure_usd: complete(9000), net_delta_adjusted_exposure_usd: complete(-4000), absolute_net_delta_adjusted_exposure_usd: complete(4000),
  },
  drawdown_pct: { value: null, coverage: { required_count: 2, available_count: 0, missing_items: ['current_equity_usd', 'peak_equity_usd'] } },
  limit_evaluations: [
    { metric: 'gross_option_market_value_usd', value: 250, limit: 300, status: 'within_limit', coverage },
    { metric: 'gross_delta_adjusted_exposure_usd', value: 9000, limit: 8000, status: 'exceeded', coverage },
    { metric: 'absolute_net_delta_adjusted_exposure_usd', value: 4000, limit: null, status: 'not_configured', coverage },
    { metric: 'drawdown_pct', value: null, limit: 5, status: 'unavailable', coverage: { required_count: 2, available_count: 0, missing_items: ['current_equity_usd', 'peak_equity_usd'] } },
  ],
};
const completeValuation = {
  model_value_status: 'complete', net_model_value: 45.5,
  net_greeks: { delta: 0.6, gamma: -0.03, theta: -0.4, vega: 1.2, rho: 0.7 },
  value_coverage: { required_count: 2, available_count: 2, missing_position_ids: [] },
  greeks_coverage: { required_count: 2, available_count: 2, missing_position_ids: [] }, issues: [],
};
const stressReport = {
  data_basis: 'caller_supplied_unverified', underlying: 'FICT', as_of: '2026-12-07T15:00:00Z', reference_spot: 100, position_count: 2,
  iv_diagnostics: {
    skew: [{ expiration: '2027-03-07T15:00:00Z', option_type: 'call', distinct_strike_count: 1, minimum_iv: 0.2, median_iv: 0.2, maximum_iv: 0.2, slope_per_log_moneyness: null, status: 'insufficient_strikes' }],
    term_structure: { points: [{ expiration: '2027-03-07T15:00:00Z', days_to_expiration: 90, observation_count: 2, minimum_iv: 0.2, median_iv: 0.25, maximum_iv: 0.3 }], slope_per_year: null, status: 'insufficient_expirations' },
  },
  reference: { spot: 100, valuation: completeValuation },
  scenarios: [
    { spot_multiplier: 1, volatility_shift: 0, decay_days: 0, spot: 100, net_value_change: 0, ...completeValuation },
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
const shadowReport = {
  data_basis: 'recorded_simulation_only', entry_count: 2, open_count: 1, closed_count: 1,
  open_simulated_pnl_usd: null, open_pnl_known_count: 0, closed_simulated_pnl_usd: -0.5, closed_pnl_known_count: 1,
};
const chainReport = readFileSync(join(root, 'pkg/broker/testdata/m26-mock-options-chain.json.fixture'), 'utf8');
const selectedFiles = {
  'options-chain.json': chainReport,
  'risk-report.json': JSON.stringify(riskReport),
  'stress-test.json': JSON.stringify(stressReport),
  'shadow-status.json': JSON.stringify(shadowReport),
};

try {
  let ready = false;
  for (let i = 0; i < 100 && web.exitCode === null && web.signalCode === null; i++) {
    try { if ((await fetch(`${origin}/report-directory`, { signal: AbortSignal.timeout(1000) })).ok) { ready = true; break; } } catch { /* startup only */ }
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
  await page.getByRole('link', { name: 'Saved CLI reports' }).click();
  await page.getByRole('heading', { name: 'Saved reports' }).waitFor();
  const pickerState = await page.evaluate(files => {
    const state = { mode: '', outsideReadCount: 0, unknownReadCount: 0, pickerCalls: 0 };
    const makeEntry = (name, content) => ({ kind: 'file', name, async getFile() { return new File([content], name, { type: 'application/json' }); } });
    window.__m26ReportPickerState = state;
    window.showDirectoryPicker = async options => {
      state.pickerCalls++;
      state.mode = options.mode;
      const symlink = state.pickerCalls > 1;
      return {
        kind: 'directory',
        async *values() {
          if (symlink) { yield makeEntry('shadow-status.json', files['shadow-status.json']); return; }
          for (const [name, content] of Object.entries(files)) yield makeEntry(name, content);
          yield { kind: 'directory', name: 'nested', async *values() { throw new Error('nested directory must not be opened'); } };
          yield { kind: 'file', name: '../risk-report.json', async getFile() { state.unknownReadCount++; throw new Error('unknown path must not be opened'); } };
        },
        async resolve(entry) { return symlink ? ['outside', entry.name] : [entry.name]; },
      };
    };
    return state;
  }, selectedFiles);
  await page.getByRole('button', { name: 'Choose report directory' }).click();
  await page.getByRole('heading', { name: 'Options chain' }).waitFor();
  await page.getByRole('heading', { name: 'Portfolio risk report' }).waitFor();
  await page.getByRole('heading', { name: 'Stress test' }).waitFor();
  await page.getByRole('heading', { name: 'Recorded shadow status' }).waitFor();
  await page.getByRole('status').filter({ hasText: 'Loaded 4 validated local reports.' }).waitFor();
  assert.equal(await page.getByText('Records', { exact: true }).count(), 1);
  assert.equal(await page.getByText('2000', { exact: true }).first().isVisible(), true);
  assert.equal(await page.getByText('Completed pages', { exact: true }).isVisible(), true);
  assert.equal(await page.getByText('20', { exact: true }).first().isVisible(), true);
  assert.equal(await page.getByText('opra feed', { exact: false }).isVisible(), true);
  assert.equal(await page.getByText('0.001', { exact: true }).isVisible(), true);
  assert.equal(await page.getByText('2.000', { exact: true }).isVisible(), true);
  assert.equal(await page.getByText('call', { exact: true }).isVisible(), true);
  assert.equal(await page.getByText('N/A', { exact: true }).count() > 0, true);
  assert.equal(await page.getByText('Missing: position-b', { exact: true }).isVisible(), true);
  assert.equal(await page.getByText(/insufficient_strikes/).isVisible(), true);
  assert.equal(await page.getByText('0/1 P&L values known', { exact: false }).isVisible(), true);
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, 'desktop document must not overflow');
  const nativePicker = await page.evaluate(() => window.__m26ReportPickerState);
  assert.equal(nativePicker.mode, 'read');
  assert.equal(nativePicker.pickerCalls, 1);
  assert.equal(nativePicker.unknownReadCount, 0);

  const chainTableRegion = page.getByRole('region', { name: 'Saved options chain rows' });
  await chainTableRegion.focus();
  assert.ok(await chainTableRegion.evaluate(el => el.scrollWidth > el.clientWidth));
  await page.setViewportSize({ width: 375, height: 812 });
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, 'mobile document must not overflow');
  assert.equal(await page.getByRole('button', { name: 'Choose report directory' }).evaluate(el => el.getBoundingClientRect().width > 0), true);
  assert.ok(await chainTableRegion.evaluate(el => el.scrollWidth > el.clientWidth));

  await page.getByRole('button', { name: 'Choose report directory' }).click();
  await page.getByRole('status').filter({ hasText: 'malformed or does not match its saved CLI schema' }).waitFor();
  assert.equal(await page.getByRole('heading', { name: 'Recorded shadow status' }).count(), 0, 'a symlink-like escape must not leave prior report data visible');
  const rejectedPicker = await page.evaluate(() => window.__m26ReportPickerState);
  assert.equal(rejectedPicker.pickerCalls, 2);
  assert.deepEqual(unexpected, [], 'no external, provider, account, or API requests');
  console.log('PASS M26 local report-directory browser: all four strict JSON types, 446 KiB 20-page mock M25 report, missingness and provenance, user-selected read-only picker, direct-child path checks, desktop/mobile layout, and no network/API calls');
} finally {
  await browser?.close();
  if (web.exitCode === null && web.signalCode === null) { web.kill('SIGTERM'); await Promise.race([webExited, delay(3000)]); }
  if (web.exitCode === null && web.signalCode === null) { web.kill('SIGKILL'); await webExited; }
  rmSync(temp, { recursive: true, force: true });
}
