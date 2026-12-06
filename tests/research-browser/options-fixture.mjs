// Public, fixed fictional UI only. No protected APIs or provider calls.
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
assert.equal(process.env.GELT_OFFLINE_OPTIONS, 'fixture-only');
assert.notEqual(process.getuid?.(), 0, 'sandboxed non-root browser required');
const browserPath = process.env.GELT_TEST_BROWSER_PATH;
assert.ok(browserPath, 'installed Chromium path required');
const root = fileURLToPath(new URL('../../', import.meta.url));
const temp = mkdtempSync(join(tmpdir(), 'gelt-fictional-options-'));
const screenshotDir = process.env.GELT_OPTIONS_SCREENSHOTS && resolve(process.env.GELT_OPTIONS_SCREENSHOTS);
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
try {
  let ready = false;
  for (let i = 0; i < 100 && web.exitCode === null && web.signalCode === null; i++) {
    try { if ((await fetch(`${origin}/options-fixture`, { signal: AbortSignal.timeout(1000) })).ok) { ready = true; break; } } catch { /* startup only */ }
    await delay(100);
  }
  assert.ok(ready, `Next startup failed: ${logs}`);
  browser = await chromium.launch({ executablePath: browserPath, chromiumSandbox: true, headless: true, env });
  const context = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const page = await context.newPage();
  const unexpected = [];
  await context.route('**/*', route => {
    const url = new URL(route.request().url());
    if (url.origin !== origin || url.pathname.startsWith('/api/')) { unexpected.push(url.pathname); return route.abort(); }
    return route.continue();
  });
  await page.goto(origin);
  await page.getByRole('link', { name: 'Fictional option-chain examples' }).click();
  await page.getByRole('heading', { name: 'Fictional option-chain observations' }).waitFor();
  const table = page.getByRole('table');
  assert.equal(await table.getByRole('row').count(), 5);
  assert.equal(await table.getByRole('columnheader').count(), 5);
  assert.equal(await table.getByRole('rowheader').count(), 4);
  assert.equal(await table.getByRole('cell', { name: '0.00', exact: true }).count(), 1);
  assert.equal(await table.getByRole('cell', { name: 'N/A', exact: true }).count(), 2);
  assert.equal(await page.getByRole('button', { name: 'Populated fixture' }).getAttribute('aria-pressed'), 'true');
  if (screenshotDir) await page.screenshot({ path: join(screenshotDir, 'desktop.png'), fullPage: true });
  await page.setViewportSize({ width: 375, height: 812 });
  const region = page.getByRole('region', { name: 'Fictional option-chain table' });
  await region.focus();
  assert.ok(await region.evaluate(el => el === document.activeElement && el.scrollWidth > el.clientWidth));
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  assert.ok(await page.getByText('On narrow screens, scroll the table sideways to see all columns.').isVisible());
  if (screenshotDir) await page.screenshot({ path: join(screenshotDir, 'narrow.png'), fullPage: true });
  assert.ok(await region.evaluate(el => {
    el.scrollLeft = el.scrollWidth;
    const [identity, , , bid, ask] = el.querySelectorAll('thead th');
    return el.scrollLeft > 0 && identity.getBoundingClientRect().right <= bid.getBoundingClientRect().left + 1 &&
      ask.getBoundingClientRect().right <= el.getBoundingClientRect().right + 1;
  }), 'narrow scrolled identity, bid and ask headers do not overlap');
  if (screenshotDir) await page.screenshot({ path: join(screenshotDir, 'narrow-scrolled.png'), fullPage: true });
  await page.getByRole('button', { name: 'Empty fixture' }).focus();
  await page.keyboard.press('Enter');
  await page.getByRole('status').filter({ hasText: 'Valid empty fixture' }).waitFor();
  assert.equal(await table.count(), 0);
  if (screenshotDir) await page.screenshot({ path: join(screenshotDir, 'empty.png'), fullPage: true });
  await page.getByRole('button', { name: 'Malformed fixture' }).click();
  await page.getByRole('status').filter({ hasText: 'Malformed fixture rejected' }).waitFor();
  assert.equal(await table.count(), 0);
  assert.equal(await page.getByText('Invalid example', { exact: true }).count(), 0);
  if (screenshotDir) await page.screenshot({ path: join(screenshotDir, 'malformed.png'), fullPage: true });
  await page.getByRole('button', { name: 'Populated fixture' }).click();
  await table.waitFor();
  assert.equal(await table.getByRole('row').count(), 5);
  assert.deepEqual(unexpected, [], 'no external or API requests');
  console.log('PASS fictional options fixture: actual Next navigation, semantic rows, zero and N/A, desktop/narrow, keyboard, empty, malformed, return to populated; no provider/API calls');
} finally {
  await browser?.close();
  if (web.exitCode === null && web.signalCode === null) { web.kill('SIGTERM'); await Promise.race([webExited, delay(3000)]); }
  if (web.exitCode === null && web.signalCode === null) { web.kill('SIGKILL'); await webExited; }
  rmSync(temp, { recursive: true, force: true });
}
