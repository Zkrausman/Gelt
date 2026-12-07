// Public, fixed fictional UI only. No protected APIs or provider calls.
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { createServer } from 'node:net';
import { mkdirSync, mkdtempSync, readFileSync, rmSync } from 'node:fs';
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
  assert.equal(await table.getByRole('columnheader').count(), 7);
  assert.equal(await table.getByRole('rowheader').count(), 4);
  assert.equal(await table.getByRole('cell', { name: '0.00', exact: true }).count(), 1);
  assert.equal(await table.getByRole('cell', { name: 'N/A', exact: true }).count(), 3);
  assert.equal(await page.getByRole('button', { name: 'Populated fixture' }).getAttribute('aria-pressed'), 'true');
  const firstRow = table.getByRole('row').nth(1);
  assert.ok((await firstRow.getByRole('cell').nth(5).innerText()).includes('35.44%'));
  assert.ok((await firstRow.getByRole('cell').nth(5).innerText()).includes('Delta'));
  assert.ok((await firstRow.getByRole('cell').nth(5).innerText()).includes('Rho'));
  await page.getByText('Fixture-only model assumptions').click();
  assert.ok(await page.getByText(/European Black–Scholes/).isVisible());
  assert.ok(await page.getByText(/does not model early exercise/).isVisible());
  assert.ok(await page.getByText(/365-day basis/).isVisible());
  assert.ok(await page.getByText(/generated the static fixture model snapshot offline/).isVisible());
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  if (screenshotDir) await page.screenshot({ path: join(screenshotDir, 'desktop.png'), fullPage: true });

  const expiration = page.getByRole('combobox', { name: 'Filter by expiration' });
  await expiration.selectOption('2027-01-15');
  assert.equal(await table.getByRole('row').count(), 3);
  assert.deepEqual(await table.getByRole('rowheader').allTextContents(), ['Fiction A', 'Fiction C']);
  await expiration.selectOption('all');
  const minimumStrike = page.getByRole('spinbutton', { name: 'Minimum strike' });
  await minimumStrike.fill('95');
  assert.deepEqual(await table.getByRole('rowheader').allTextContents(), ['Fiction C', 'Fiction D']);
  await minimumStrike.fill('101');
  await page.getByRole('spinbutton', { name: 'Maximum strike' }).fill('99');
  await page.getByRole('status').filter({ hasText: 'No fictional rows match' }).waitFor();
  assert.equal(await table.count(), 0);
  await page.getByRole('button', { name: 'Clear filters and sort' }).click();
  await table.waitFor();

  const ivHeader = table.getByRole('columnheader', { name: 'Fixture model (IV / Greeks)' });
  await ivHeader.getByRole('button').click();
  assert.equal(await ivHeader.getAttribute('aria-sort'), 'ascending');
  assert.deepEqual(await table.getByRole('rowheader').allTextContents(), ['Fiction B', 'Fiction A', 'Fiction C', 'Fiction D']);
  await ivHeader.getByRole('button').click();
  assert.equal(await ivHeader.getAttribute('aria-sort'), 'descending');
  assert.deepEqual(await table.getByRole('rowheader').allTextContents(), ['Fiction C', 'Fiction A', 'Fiction B', 'Fiction D']);
  await page.getByRole('button', { name: 'Clear filters and sort' }).click();

  await page.setViewportSize({ width: 375, height: 812 });
  const region = page.getByRole('region', { name: 'Fictional option-chain table' });
  await region.focus();
  assert.ok(await region.evaluate(el => el === document.activeElement && el.scrollWidth > el.clientWidth));
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  assert.equal(await page.getByLabel('Filter by expiration').evaluate(el => el.getBoundingClientRect().width > 0), true);
  assert.equal(await page.getByLabel('Minimum strike').evaluate(el => el.getBoundingClientRect().width > 0), true);
  assert.equal(await page.getByLabel('Maximum strike').evaluate(el => el.getBoundingClientRect().width > 0), true);
  assert.ok(await page.getByText('On narrow screens, scroll the table sideways to see all columns.').isVisible());
  if (screenshotDir) await page.screenshot({ path: join(screenshotDir, 'narrow.png'), fullPage: true });
  const scrolledHeaders = await region.evaluate(el => {
    const headers = el.querySelectorAll('thead th');
    const identity = headers[0], bid = headers[4], ask = headers[5];
    const identityRight = identity.getBoundingClientRect().right;
    const bidLeft = bid.getBoundingClientRect().left;
    el.scrollLeft = Math.max(0, Math.min(el.scrollWidth - el.clientWidth, el.scrollLeft + bidLeft - identityRight));
    const identityBounds = identity.getBoundingClientRect(), bidBounds = bid.getBoundingClientRect();
    const askBounds = ask.getBoundingClientRect(), regionBounds = el.getBoundingClientRect();
    const insideRegion = bounds => bounds.left >= regionBounds.left - 1 && bounds.right <= regionBounds.right + 1;
    return {
      ok: el.scrollLeft > 0 && insideRegion(identityBounds) && insideRegion(bidBounds) && insideRegion(askBounds) &&
        identityBounds.right <= bidBounds.left + 1,
      scrollLeft: el.scrollLeft,
      regionWidth: el.clientWidth,
      identityRight: identityBounds.right,
      bidLeft: bidBounds.left,
      askRight: askBounds.right,
      regionRight: regionBounds.right,
    };
  });
  assert.ok(scrolledHeaders.ok, `narrow scrolled headers overlap or clip: ${JSON.stringify(scrolledHeaders)}`);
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
  const evidenceFile = page.getByLabel('Choose report file (up to 256 KiB)');
  const loadEvidence = async (name, text) => evidenceFile.setInputFiles({ name, mimeType: 'text/plain', buffer: Buffer.from(text) });
  const statusReport = `GELT SHADOW STATUS (RECORDED SIMULATION ONLY; NOT LIVE)
Journal rows only; no market refresh, account or capital-integrity assertion.
Recorded entries: 0 (open=0 closed=0)
Recorded open simulated P&L (USD): unknown (0/0 known)
Recorded closed simulated P&L (USD): unknown (0/0 known)
`;
  await loadEvidence('status.txt',statusReport);
  await page.getByRole('heading',{name:'Recorded shadow status (shadow-status)'}).waitFor();
  assert.equal(await page.locator('pre').textContent(),statusReport);
  assert.ok(await page.getByText('N/A — not supplied by this CLI output.').isVisible());
  const optionsReport = `OFFLINE FIXTURE ONLY — live lookup, source and page linkage unverified
READ-ONLY OPTIONS INFORMATION — not execution authority or advice
Supplied fixture option chain — declared underlying=DEMO expiry=2026-08-21
Requested feed: opra (entitlement and freshness unverified)
Returned records: 1 | completed pages: 1
DEMO260821C00200000 | quote bid=0 ask=0.25 bid-size=0 ask-size=2 at=2026-08-20T14:03:04.123456789Z | trade=N/A | IV=N/A | delta=N/A gamma=N/A theta=N/A vega=N/A rho=N/A
N/A means not supplied, not zero. No account or order permission verified.
`;
  await loadEvidence('options.txt',optionsReport);
  await page.getByRole('heading',{name:'Offline options-chain fixture report'}).waitFor();
  assert.equal(await page.locator('time').textContent(),'2026-08-20T14:03:04.123456789Z');
  assert.equal(await page.locator('pre').textContent(),optionsReport);
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  if (screenshotDir) await page.screenshot({ path: join(screenshotDir,'supplied-narrow.png'), fullPage:true });
  await page.setViewportSize({width:1280,height:800});
  if (screenshotDir) await page.screenshot({ path: join(screenshotDir,'supplied-desktop.png'), fullPage:true });
  const receiptRows = JSON.parse(readFileSync(join(root,'pkg/shadow/testdata/m13-synthetic-order-journal.json.fixture'),'utf8'));
  const receiptReport = JSON.stringify({ source:'SYNTHETIC-FIXTURE-ONLY', state:'FULL_FILL_RECORDED', requested_quantity:2, acknowledgment_recorded:true, recorded_fill_quantity:2, records:receiptRows },null,2)+'\n';
  await loadEvidence('receipt.json',receiptReport);
  await page.getByRole('heading',{name:'Synthetic order-journal receipt (shadow-receipt)'}).waitFor();
  assert.equal(await page.locator('time').count(),4);
  assert.equal(await page.locator('pre').textContent(),receiptReport);
  await loadEvidence('account.txt','Paper account diagnostic: read validated (read-only; not execution authority).\n');
  await page.getByRole('heading',{name:'Paper-account diagnostic confirmation'}).waitFor();
  assert.ok(await page.getByText('Confirmation text only; balances, account identity, permissions and execution authority are unavailable.').isVisible());
  await loadEvidence('bad.txt','APCA_API_KEY_ID=synthetic-private-canary');
  await page.getByRole('status').filter({hasText:'Unsupported or malformed report'}).waitFor();
  assert.equal(await page.locator('pre').count(),0);
  assert.equal(await page.getByText('synthetic-private-canary',{exact:false}).count(),0);
  await loadEvidence('empty.txt','');
  await page.getByRole('status').filter({hasText:'Supplied report is empty'}).waitFor();
  await loadEvidence('large.txt','x'.repeat(256*1024+1));
  await page.getByRole('status').filter({hasText:'Report exceeds the local 256 KiB limit'}).waitFor();
  await loadEvidence('status.txt',statusReport);
  await page.getByRole('heading',{name:'Recorded shadow status (shadow-status)'}).waitFor();
  await page.getByRole('button',{name:'Clear supplied report'}).focus(); await page.keyboard.press('Enter');
  await page.getByRole('status').filter({hasText:'No report supplied'}).waitFor();
  assert.equal(await page.locator('pre').count(),0);
  assert.deepEqual(unexpected, [], 'no external or API requests');
  console.log('PASS fictional options fixture: actual Next navigation, generated IV/Greeks and assumptions, expiration/strike filtering, numeric IV sorting with unavailable last, desktop/narrow responsive layout, keyboard, empty/malformed, return to populated; supplied CLI reports and clearing; no provider/API calls');
} finally {
  await browser?.close();
  if (web.exitCode === null && web.signalCode === null) { web.kill('SIGTERM'); await Promise.race([webExited, delay(3000)]); }
  if (web.exitCode === null && web.signalCode === null) { web.kill('SIGKILL'); await webExited; }
  rmSync(temp, { recursive: true, force: true });
}
