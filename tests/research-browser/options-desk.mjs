// M32 supplied-report acceptance. All evidence comes from the M33 synthetic
// Go CLI pipeline and is selected through the page's explicit local-file inputs.
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { createServer } from 'node:net';
import { existsSync, lstatSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { setTimeout as delay } from 'node:timers/promises';
import { chromium } from '@playwright/test';

assert.deepEqual(process.argv.slice(2), ['--offline-test-only']);
assert.equal(process.env.NODE_ENV, 'test');
assert.equal(process.env.GELT_OFFLINE_OPTIONS_DESK, 'fixture-only');
assert.equal(typeof process.getuid, 'function', 'Linux user identity required');
assert.notEqual(process.getuid?.(), 0, 'sandboxed non-root browser required');
const browserPath = process.env.GELT_TEST_BROWSER_PATH;
assert.ok(browserPath && existsSync(browserPath), 'installed sandboxed Chromium path required');

const root = fileURLToPath(new URL('../../', import.meta.url));
assert.ok(process.env.GELT_OPTIONS_DESK_FIXTURE_DIR, 'synthetic M29/M30/M31 fixture directory required');
const fixtureDir = resolve(process.env.GELT_OPTIONS_DESK_FIXTURE_DIR ?? '');
const fixturePaths = {
  m29: join(fixtureDir, 'm29-enriched.json'),
  m30: join(fixtureDir, 'm30-spreads.json'),
  m31: join(fixtureDir, 'm31-observations.json'),
};
for (const [kind, path] of Object.entries(fixturePaths)) {
  assert.equal(lstatSync(path).isFile(), true, `${kind} report must be a regular supplied fixture`);
}

const temp = mkdtempSync(join(tmpdir(), 'gelt-options-desk-'));
const screenshotDir = process.env.GELT_OPTIONS_DESK_SCREENSHOTS && resolve(process.env.GELT_OPTIONS_DESK_SCREENSHOTS);
if (screenshotDir) mkdirSync(screenshotDir, { recursive: true });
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
      if ((await fetch(`${origin}/options-desk`, { signal: AbortSignal.timeout(1000) })).ok) { ready = true; break; }
    } catch { /* startup only */ }
    await delay(100);
  }
  assert.ok(ready, `Next startup failed: ${logs}`);
  browser = await chromium.launch({ executablePath: browserPath, chromiumSandbox: true, headless: true, env });
  const context = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const page = await context.newPage();
  const unexpected = [];
  await context.route('**/*', route => {
    const url = new URL(route.request().url());
    if (url.origin !== origin || url.pathname.startsWith('/api/')) {
      unexpected.push(`${route.request().method()} ${url.href}`);
      return route.abort();
    }
    return route.continue();
  });
  await page.goto(`${origin}/options-desk`, { waitUntil: 'networkidle' });
  await page.getByRole('heading', { name: 'Options desk' }).waitFor();
  assert.equal(await page.getByText('Caller-supplied evidence · unverified', { exact: true }).isVisible(), true);
  assert.equal(await page.getByText('Trading disabled', { exact: true }).isVisible(), true);
  assert.equal(await page.getByText('No chain loaded. Choose a local M29 JSON report above.', { exact: true }).isVisible(), true);
  assert.equal(await page.getByText('Select a local M30 report to inspect the explicitly supplied structures.', { exact: true }).isVisible(), true);
  assert.equal(await page.getByText('Choose a local M31 JSON journal to inspect recorded observations.', { exact: true }).isVisible(), true);

  const timings = {};
  const parseTiming = async () => {
    for (let i = 0; i < 50; i++) {
      const text = await page.locator('footer').innerText();
      const match = /Report parse ([\d.]+) ms/.exec(text);
      if (match) return Number(match[1]);
      await delay(10);
    }
    throw new Error('rendered parse timing unavailable');
  };
  const interactionTiming = async () => {
    for (let i = 0; i < 50; i++) {
      const text = await page.locator('footer').innerText();
      const match = /Control update ([\d.]+) ms/.exec(text);
      if (match) return Number(match[1]);
      await delay(10);
    }
    throw new Error('rendered control update timing unavailable');
  };
  await page.getByLabel('M29 · Enriched option chain').setInputFiles(fixturePaths.m29);
  await page.getByText('9 supplied contracts · spot 100', { exact: true }).waitFor();
  timings.m29ParseMs = await parseTiming();
  assert.equal(await page.getByRole('img', { name: 'implied volatility by strike' }).count(), 1);
  const optionRows = page.getByRole('region', { name: 'Supplied option chain' });
  assert.ok((await optionRows.innerText()).includes('stale_quote'));
  await page.getByLabel('Measure').selectOption('delta');
  await page.getByRole('img', { name: 'delta by strike' }).waitFor();
  await page.getByLabel('Expiration').selectOption('2027-03-19');
  await page.getByLabel('Option type').selectOption('call');
  timings.controlUpdateMs = await interactionTiming();
  assert.equal(await page.getByRole('img', { name: 'delta by strike' }).count(), 1);

  await page.getByLabel('M30 · Spread analysis').setInputFiles(fixturePaths.m30);
  await page.getByText('5 explicitly supplied structures', { exact: true }).waitFor();
  timings.m30ParseMs = await parseTiming();
  const structure = page.getByLabel('Structure');
  const payoff = page.getByRole('img', { name: 'Hypothetical expiration payoff curve' });
  await payoff.waitFor();
  await structure.selectOption('1');
  const spreadSection = page.locator('section[aria-labelledby="spread-title"]');
  assert.equal(await structure.inputValue(), '1');
  assert.ok((await spreadSection.innerText()).includes('2/2'));
  assert.ok((await spreadSection.innerText()).includes('1/2'));
  assert.ok((await spreadSection.innerText()).includes('Unavailable'));
  assert.equal(await payoff.count(), 0, 'partial model coverage suppresses the payoff chart');
  await structure.selectOption('4');
  assert.equal(await structure.inputValue(), '4');
  assert.ok((await structure.locator('option').nth(4).textContent()).includes('one-nanosecond-stale'));
  assert.ok((await spreadSection.innerText()).includes('1/2'));
  assert.ok((await spreadSection.innerText()).includes('Unavailable'));
  assert.equal(await payoff.count(), 0, 'stale quote coverage suppresses the payoff chart');

  const replacement = JSON.parse(readFileSync(fixturePaths.m30, 'utf8'));
  replacement.input.structures = replacement.input.structures.slice(0, 1);
  replacement.structures = replacement.structures.slice(0, 1);
  const replacementPath = join(temp, 'm30-replacement.json');
  writeFileSync(replacementPath, JSON.stringify(replacement));
  await page.getByLabel('M30 · Spread analysis').setInputFiles(replacementPath);
  await page.getByText('1 explicitly supplied structures', { exact: true }).waitFor();
  assert.equal(await structure.inputValue(), '0', 'replacement report resets selection to its first structure');
  assert.equal(await structure.locator('option').count(), 1);

  await page.getByLabel('M31 · Observation journal').setInputFiles(fixturePaths.m31);
  await page.getByText('1 entries · supplied status', { exact: true }).waitFor();
  timings.m31ParseMs = await parseTiming();
  assert.equal(await page.getByText('Risk · unavailable', { exact: true }).isVisible(), true);
  assert.equal(await page.getByText('Circuit breaker · unavailable', { exact: true }).isVisible(), true);
  assert.equal(await page.getByText('These are historical values supplied in the selected file. They do not describe current runtime state.', { exact: true }).isVisible(), true);
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, 'desktop page must not overflow');
  if (screenshotDir) await page.screenshot({ path: join(screenshotDir, 'options-desk-desktop.png'), fullPage: true });

  await page.setViewportSize({ width: 390, height: 844 });
  await page.evaluate(() => new Promise(resolveFrame => requestAnimationFrame(() => requestAnimationFrame(resolveFrame))));
  await page.evaluate(() => window.scrollTo(0, 0));
  await delay(50);
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, 'mobile page must not overflow');
  assert.equal(await page.getByLabel('M29 · Enriched option chain').isVisible(), true);
  if (screenshotDir) await page.screenshot({ path: join(screenshotDir, 'options-desk-mobile.png'), fullPage: true });
  assert.deepEqual(unexpected, [], 'no external, provider, account, or API requests');
  console.log(`PASS M32 supplied-report desk: M29 multi-expiry filters, M30 analyzed/partial/stale states and payoff suppression, M31 supplied statuses, desktop/mobile layout, local requests only; parse ms ${JSON.stringify(timings)}`);
} finally {
  await browser?.close();
  if (web.exitCode === null && web.signalCode === null) { web.kill('SIGTERM'); await Promise.race([webExited, delay(3000)]); }
  if (web.exitCode === null && web.signalCode === null) { web.kill('SIGKILL'); await webExited; }
  rmSync(temp, { recursive: true, force: true });
}
