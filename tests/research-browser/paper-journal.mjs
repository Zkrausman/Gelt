// M36 read-only M18 journal acceptance. Browser inputs and observations are
// synthetic/local; the page must never contact an API or provider.
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { createServer } from 'node:net';
import { existsSync, lstatSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { setTimeout as delay } from 'node:timers/promises';
import { chromium } from '@playwright/test';

assert.deepEqual(process.argv.slice(2), ['--offline-test-only']);
assert.equal(process.env.NODE_ENV, 'test');
assert.equal(process.env.GELT_OFFLINE_PAPER_JOURNAL, 'fixture-only');
assert.equal(typeof process.getuid, 'function', 'Linux user identity required');
assert.notEqual(process.getuid?.(), 0, 'sandboxed non-root browser required');
const browserPath = process.env.GELT_TEST_BROWSER_PATH;
assert.ok(browserPath && existsSync(browserPath), 'installed sandboxed Chromium path required');
const root = fileURLToPath(new URL('../../', import.meta.url));
const fixtureDir = resolve(process.env.GELT_OPTIONS_DESK_FIXTURE_DIR ?? '');
const observationsPath = join(fixtureDir, 'm31-observations.json');
assert.ok(process.env.GELT_OPTIONS_DESK_FIXTURE_DIR, 'synthetic M31 fixture directory required');
assert.equal(lstatSync(observationsPath).isFile(), true, 'M31 fixture must be a regular local file');

const temp = mkdtempSync(join(tmpdir(), 'gelt-paper-journal-'));
const screenshotDir = process.env.GELT_PAPER_JOURNAL_SCREENSHOTS && resolve(process.env.GELT_PAPER_JOURNAL_SCREENSHOTS);
if (screenshotDir) mkdirSync(screenshotDir, { recursive: true });
const controlPath = join(temp, 'm18-control-fixture.json');
writeFileSync(controlPath, JSON.stringify({
  schema_version: 1, initialized: true, account_id: 'f4a5c3d2-1b0e-4a79-8c61-2de30f7a914b',
  updated_at: '2026-12-10T14:22:31.123456789Z', session_date: '2026-12-10',
  day_start_equity_usd: 12345.67, high_water_equity_usd: 12789.01,
  breaker_tripped: true, lockout_latched: true, lockout_reason: 'breaker_tripped',
  reconciliation_pending: true, pending_client_order_id: 'PRIVATE_PENDING_SENTINEL_123',
}));
const uninitializedControlPath = join(temp, 'm18-uninitialized-control-fixture.json');
writeFileSync(uninitializedControlPath, JSON.stringify({
  schema_version: 1, initialized: false, updated_at: '2026-12-10T14:22:31Z',
  breaker_tripped: false, lockout_latched: false, reconciliation_pending: false,
}));
const preInitializationLockoutPath = join(temp, 'm18-pre-initialization-lockout-fixture.json');
writeFileSync(preInitializationLockoutPath, JSON.stringify({
  schema_version: 1, initialized: false, updated_at: '2026-12-10T14:22:31Z',
  breaker_tripped: false, lockout_latched: true, lockout_reason: 'operator_kill_switch',
  reconciliation_pending: false,
}));
const preInitializationBreakerPath = join(temp, 'm18-pre-initialization-breaker-fixture.json');
writeFileSync(preInitializationBreakerPath, JSON.stringify({
  schema_version: 1, initialized: false, updated_at: '2026-12-10T14:22:31Z',
  breaker_tripped: true, lockout_latched: true, lockout_reason: 'breaker_tripped',
  reconciliation_pending: false,
}));

const probe = createServer();
await new Promise((resolveProbe, reject) => { probe.once('error', reject); probe.listen(0, '127.0.0.1', resolveProbe); });
const port = probe.address().port;
await new Promise(resolveProbe => probe.close(resolveProbe));
const origin = `http://127.0.0.1:${port}`;
const env = { PATH: process.env.PATH ?? '', HOME: temp, NODE_ENV: 'production', NEXT_TELEMETRY_DISABLED: '1', TZ: 'UTC' };
const web = spawn(process.execPath, [join(root, 'v2/node_modules/next/dist/bin/next'), 'start', '--hostname', '127.0.0.1', '--port', String(port)], {
  cwd: join(root, 'v2/web'), env, stdio: ['ignore', 'pipe', 'pipe'],
});
const webExited = new Promise(resolveExit => web.once('exit', resolveExit));
let logs = '', browser;
web.stdout.on('data', chunk => { logs = (logs + chunk).slice(-4000); });
web.stderr.on('data', chunk => { logs = (logs + chunk).slice(-4000); });

try {
  let ready = false;
  for (let i = 0; i < 100 && web.exitCode === null && web.signalCode === null; i++) {
    try {
      if ((await fetch(`${origin}/paper-journal`, { signal: AbortSignal.timeout(1000) })).status === 200) { ready = true; break; }
    } catch { /* server is still starting */ }
    await delay(100);
  }
  assert.ok(ready, `built Next server did not become ready: ${logs}`);
  browser = await chromium.launch({ executablePath: browserPath, chromiumSandbox: true, headless: true, env });
  const context = await browser.newContext({ viewport: { width: 1280, height: 900 } });
  const page = await context.newPage();
  const unexpected = [], consoleIssues = [];
  page.on('console', message => { if (message.type() === 'error' || message.type() === 'warning') consoleIssues.push(`${message.type()}: ${message.text()}`); });
  page.on('pageerror', error => consoleIssues.push(`pageerror: ${error.message}`));
  await context.route('**/*', route => {
    const url = new URL(route.request().url());
    if (url.origin !== origin || url.pathname === '/api' || url.pathname.startsWith('/api/')) {
      unexpected.push(`${route.request().method()} ${url.href}`);
      return route.abort();
    }
    return route.continue();
  });
  await page.goto(`${origin}/paper-journal`, { waitUntil: 'networkidle' });
  await page.getByRole('heading', { name: 'Paper journal' }).waitFor();
  assert.equal(await page.getByText('Selected local snapshot · M18 schema · paper/mock origin unverified', { exact: true }).isVisible(), true);
  assert.equal(await page.getByText('No control snapshot loaded.', { exact: true }).isVisible(), true);
  assert.equal(await page.getByText('Trading disabled · local files only · no execution controls', { exact: true }).isVisible(), true);

  await page.getByLabel('Choose control snapshot').setInputFiles(controlPath);
  await page.getByText('Schema checked · selected local control file · read only', { exact: true }).waitFor();
  const visible = await page.locator('body').innerText();
  assert.match(visible, /Breaker tripped\s+Yes/);
  assert.match(visible, /Lockout reason\s+breaker tripped/);
  assert.match(visible, /Reconciliation pending\s+Yes/);
  for (const secret of ['f4a5c3d2', '12345.67', '12789.01', 'PRIVATE_PENDING_SENTINEL_123', 'm18-control-fixture.json']) {
    assert.equal(visible.includes(secret), false, `private control detail appeared in rendered text: ${secret}`);
  }
  const dom = await page.locator('body').innerHTML();
  for (const secret of ['f4a5c3d2', '12345.67', '12789.01', 'PRIVATE_PENDING_SENTINEL_123']) {
    assert.equal(dom.includes(secret), false, `private control detail appeared in the DOM: ${secret}`);
  }

  await page.getByLabel('Choose control snapshot').setInputFiles(uninitializedControlPath);
  await page.getByText('Not initialized', { exact: true }).first().waitFor();
  const uninitializedVisible = await page.locator('body').innerText();
  assert.match(uninitializedVisible, /Initialized\s+No/);
  assert.match(uninitializedVisible, /Recorded session date\s+Not initialized/);
  assert.match(uninitializedVisible, /Breaker tripped\s+Not initialized/);
  assert.match(uninitializedVisible, /Lockout latched\s+Not initialized/);
  assert.match(uninitializedVisible, /Lockout reason\s+Not initialized/);
  assert.match(uninitializedVisible, /Reconciliation pending\s+Not initialized/);

  await page.getByLabel('Choose control snapshot').setInputFiles(preInitializationLockoutPath);
  await page.getByText('operator kill switch', { exact: true }).waitFor();
  const preInitializationLockoutVisible = await page.locator('body').innerText();
  assert.match(preInitializationLockoutVisible, /Breaker tripped\s+Not initialized/);
  assert.match(preInitializationLockoutVisible, /Lockout latched\s+Yes/);
  assert.match(preInitializationLockoutVisible, /Lockout reason\s+operator kill switch/);
  assert.match(preInitializationLockoutVisible, /Reconciliation pending\s+Not initialized/);

  await page.getByLabel('Choose control snapshot').setInputFiles(preInitializationBreakerPath);
  await page.getByText('breaker tripped', { exact: true }).waitFor();
  const preInitializationBreakerVisible = await page.locator('body').innerText();
  assert.match(preInitializationBreakerVisible, /Breaker tripped\s+Yes/);
  assert.match(preInitializationBreakerVisible, /Lockout latched\s+Yes/);
  assert.match(preInitializationBreakerVisible, /Lockout reason\s+breaker tripped/);
  assert.match(preInitializationBreakerVisible, /Reconciliation pending\s+Not initialized/);

  await page.getByLabel('Choose observation journal').setInputFiles(observationsPath);
  await page.getByText(/\d+ entr(?:y|ies) · supplied status · historical/).waitFor();
  assert.equal(await page.getByText('Evidence basis').first().isVisible(), true);
  assert.equal(await page.getByText('Caller-supplied · unverified').first().isVisible(), true);
  await page.getByLabel('Choose lifecycle export').setInputFiles(join(root, 'tests/research-browser/lifecycle.json'));
  await page.getByText('manual pause', { exact: true }).last().waitFor();
  const lifecycle = await page.getByRole('region', { name: 'Strategy lifecycle' }).innerText();
  assert.match(lifecycle, /btc\.momentum · revision 2/);
  assert.match(lifecycle, /paper-allocated/);
  assert.match(lifecycle, /2026-01-03T00:00:00Z · stale/);
  assert.match(lifecycle, /Virtual\s+\$0\.198000 P\/L/);
  assert.match(lifecycle, /Hosted\s+Unknown/);
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, 'desktop page must not overflow');
  if (screenshotDir) await page.screenshot({ path: join(screenshotDir, 'paper-journal-desktop.png'), fullPage: true });

  await page.setViewportSize({ width: 390, height: 844 });
  await page.evaluate(() => new Promise(resolveFrame => requestAnimationFrame(() => requestAnimationFrame(resolveFrame))));
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, 'mobile page must not overflow');
  assert.equal(await page.getByLabel('Choose control snapshot').isVisible(), true);
  assert.equal(await page.getByRole('heading', { name: 'Recorded risk and breaker states' }).isVisible(), true);
  if (screenshotDir) await page.screenshot({ path: join(screenshotDir, 'paper-journal-mobile.png'), fullPage: true });
  assert.deepEqual(unexpected, [], 'no external, provider, account, or API requests');
  assert.deepEqual(consoleIssues, [], 'no browser console or runtime errors');
  console.log(`PASS M36 read-only paper journal: validated/redacted control snapshot, historical observations, desktop/mobile layout, local requests only`);
} finally {
  await browser?.close();
  if (web.exitCode === null && web.signalCode === null) { web.kill('SIGTERM'); await Promise.race([webExited, delay(3000)]); }
  if (web.exitCode === null && web.signalCode === null) { web.kill('SIGKILL'); await webExited; }
  rmSync(temp, { recursive: true, force: true });
}
