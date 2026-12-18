// Synthetic owner -> built Next -> authenticated worker -> disposable campaign inbox.
// No host manager, private configuration, credentials, live data or broker adapter.
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { createHash, randomBytes } from 'node:crypto';
import { existsSync, mkdirSync, rmSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { once } from 'node:events';
import { setTimeout as wait } from 'node:timers/promises';
import { chromium, expect } from '@playwright/test';
import { childEnvironment, root, launch, ready } from '../../v2/scripts/runtime.mjs';
import { createWorker } from '../../v2/worker/dist/service.js';
import { ObserverControl } from '../../v2/worker/dist/observer.js';
import { AUTHORITY, RELEASE } from '../../v2/worker/dist/observer-receipt.js';
import { DAY, SLOT, START_LEAD } from '../../v2/worker/dist/observer-contract.js';
import { readPrivate, writePrivateNew, replacePrivate } from '../../v2/worker/dist/private-files.js';
import { storageFixture } from '../../v2/worker/dist/storage-fixture.js';

assert.deepEqual(process.argv.slice(2), ['--offline-test-only']);
assert.equal(process.env.NODE_ENV, 'test');
assert.equal(process.env.GELT_OFFLINE_OBSERVER, 'fixture-only');
assert.notEqual(process.getuid(), 0);
const browserPath = process.env.GELT_TEST_BROWSER_PATH;
assert.ok(browserPath && existsSync(browserPath));
const screenshots = process.env.GELT_OBSERVER_SCREENSHOTS;
if (screenshots) mkdirSync(resolve(screenshots), { recursive: true });
const origin = 'http://127.0.0.1:3000';
const token = () => randomBytes(32).toString('base64url');
const secret = token(), temp = storageFixture('gelt-observer-test-');
const dirs = [temp], issues = [], requests = [];
const config = join(temp, 'bff.json');
let web, browser, worker;
const closeWorker = async () => {
  if (!worker?.listening) return;
  worker.closeAllConnections();
  await new Promise(resolve => worker.close(resolve));
};
const stopWeb = async () => {
  if (!web || web.exitCode !== null || web.signalCode !== null) return;
  const exited = once(web, 'exit');
  if (web.connected) web.send({ type: 'gelt:shutdown' });
  await Promise.race([exited, wait(4000, undefined, { ref: false })]);
  if (web.exitCode === null && web.signalCode === null) { web.kill('SIGKILL'); await exited; }
};

async function exercise(reason, width) {
  const fixture = storageFixture('gelt-observer-window-'); dirs.push(fixture);
  const from = Date.UTC(2026, 11, 18, 13, 58);
  const binding = { run: token(), from, until: from + DAY };
  let now = from + START_LEAD;
  const idle = { calls: 0, settledMicros: 0, holdsMicros: 0 };
  const facts = {
    ...binding, authority: AUTHORITY, revision: RELEASE, source: 'fixture', state: 'prepared',
    gates: { operatorConnected: true, release: true, ownerApproval: true, supervision: true, rollback: true,
      clock: true, flatExclusivePaper: true, freeFeed: true, noLocalIncident: true },
    evidence: { observations: 0, slots: [], lastSlot: 0, lastHash: null, receipt: null }, stop: null,
    budget: { month: '2026-12', local: { ...idle, calls: 1, settledMicros: 3135 }, run: idle },
  };
  function publish() {
    replacePrivate(join(fixture, 'snapshot.json'), JSON.stringify({ ...facts, asOf: now }));
  }
  function record(n) {
    const slots = Array.from({ length: n }, (_, i) => (from + START_LEAD + i * SLOT) / 1000);
    const lastSlot = slots.at(-1);
    const slot = lastSlot * 1000;
    const utc = ms => new Date(slot + ms).toISOString().replace(/\.?0+Z$/, 'Z');
    const receipt = JSON.stringify({
      known_local_microusd: 3135, incremental_spend_microusd: 0, external_exposure: 'unknown', revision: RELEASE,
      slot_end_utc: utc(0), started_utc: utc(30000), paper_flat_utc: utc(31000),
      btc_received_utc: utc(31455), eth_received_utc: utc(32678), collected_utc: utc(33000), admitted_utc: utc(34000),
      btc_usd: 88124.60, eth_usd: 3145.21,
    });
    facts.evidence = { observations: n, slots, lastSlot, lastHash: createHash('sha256').update(receipt).digest('hex'), receipt };
    now = slot + 35000;
    publish();
  }
  const asserted = name => assert.deepEqual(JSON.parse(readPrivate(join(fixture, name + '.request'))), { ...binding, issued: now });
  publish();
  const observer = new ObserverControl(fixture, { ...binding, knownLocalMicros: 3135 }, 'fixture', () => now);
  worker = createWorker(undefined, secret, undefined, undefined, undefined, undefined, observer);
  worker.listen(4100, '127.0.0.1');
  await once(worker, 'listening');
  const bootstrap = token();
  writePrivateNew(join(temp, 'bootstrap.json'), JSON.stringify({
    digest: createHash('sha256').update(bootstrap).digest('hex'), expiresAt: Date.now() + 90000,
  }));
  const context = await browser.newContext({ viewport: { width, height: width < 600 ? 844 : 970 }, serviceWorkers: 'block' });
  const page = await context.newPage();
  page.on('console', message => { if (['warning', 'error'].includes(message.type())) issues.push(message.type()+ ' ' + message.text().slice(0,300).replace(/[A-Za-z0-9_-]{36,}/g, '[redacted]')); });
  page.on('pageerror', () => issues.push('pageerror'));
  await context.route('**/*', route => {
    const req = route.request(), url = new URL(req.url());
    const allowed = ['/api/connection/bootstrap', '/api/connection/observer-status', '/api/connection/observer-start', '/api/connection/observer-stop'];
    if (url.origin !== origin || (!url.pathname.startsWith('/_next/static/') &&
        !['/connect', '/observer', '/icon.jpg', '/manifest.webmanifest', ...allowed].includes(url.pathname)) ||
        (url.pathname.startsWith('/api/') && (!allowed.includes(url.pathname) || req.method() !== 'POST' || url.search))) {
      issues.push('off-scope request'); return route.abort();
    }
    requests.push(url.pathname);
    return route.continue();
  });
  const start = page.getByRole('button', { name: 'Start', exact: true });
  const stop = page.getByRole('button', { name: 'Emergency Stop', exact: true });
  const state = (text) => expect(page.getByRole('status')).toHaveText(text, { timeout: 9500 });
  async function capture(label) {
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    if (screenshots) await page.screenshot({ path: join(screenshots, label + '.png'), fullPage: true });
  }
  try {
    const response = await page.goto(origin + '/observer');
    assert.equal(response.headers()['x-frame-options'], 'DENY');
    await state('Owner session required');
    await expect(start).toBeDisabled(); await expect(stop).toBeDisabled();
    await page.getByRole('navigation').getByRole('link', { name: 'Owner session' }).click();
    await page.getByLabel('One-use owner bootstrap', { exact: true }).fill(bootstrap);
    await page.getByRole('button', { name: 'Open owner session', exact: true }).click();
    await expect(page.getByText(/Owner session opened/)).toBeVisible();
    await page.getByRole('navigation').getByRole('link', { name: '24h observer' }).click();
    await state('Ready');
    await expect(page.getByRole('timer')).toHaveText(/^23:5[78]:/);
    await expect(page.getByText('Auto-stop · 2026-12-19 13:58:00 UTC')).toBeVisible();
    await expect(page.getByText(/All prices, activity and spend are synthetic/)).toBeVisible();
    await expect(page.getByText('$0.003135', { exact: true })).toBeVisible();
    await expect(stop).toBeDisabled();
    if (reason === 'expiry') await capture('ready-desktop');
    const startResponse = page.waitForResponse(origin + '/api/connection/observer-start');
    await start.click();
    assert.equal((await startResponse).status(), 200);
    await state('Start requested');
    asserted('start');
    await expect(start).toBeDisabled();
    assert.equal(observer.claimStart(), binding.run);
    facts.state = 'active'; record(37);
    await state('Observing');
    await expect(page.getByRole('progressbar')).toHaveAttribute('value', '37');
    await expect(page.getByText('$88,124.60', { exact: true })).toBeVisible();
    await expect(page.getByText('$3,145.21', { exact: true })).toBeVisible();
    await expect(page.getByText(/Fresh ·/)).toBeVisible();
    await expect(stop).toBeEnabled();
    await capture('running-' + width);
    now += 121000;
    publish();
    await expect(page.getByText(/Stale ·/)).toBeVisible({ timeout: 9500 });
    const timer = page.getByRole('timer');
    const time = await timer.innerText();
    await expect(timer).not.toHaveText(time);
    await page.reload();
    await state('Observing');
    await expect(start).toBeDisabled();
    if (reason === 'emergency') {
      facts.budget = null;
      facts.evidence.receipt = facts.evidence.receipt.replace('3145.21', '3145.22');
      publish();
      await state('Status unconfirmed');
      await expect(page.getByText('Paired receipts unavailable')).toBeVisible();
      assert.equal(await page.getByText('$0.003135', { exact: true }).count(), 0);
      await expect(stop).toBeEnabled();
      const stopResponse = page.waitForResponse(origin + '/api/connection/observer-stop');
      await stop.click();
      assert.equal((await stopResponse).status(), 200);
      await state('Confirming stop');
      asserted('stop');
      facts.budget = { month: '2026-12', local: { ...idle, calls: 1, settledMicros: 3135 }, run: idle };
      const stoppedAt = now;
      record(37);
      now = stoppedAt;
    } else {
      record(288);
      now = binding.until;
      publish();
      await state('Confirming stop');
      await expect(page.getByRole('progressbar')).toHaveAttribute('value', '288');
      assert.equal(existsSync(join(fixture, 'stop.request')), false);
    }
    assert.equal(await page.getByText(/^Stopped/).count(), 0);
    const trigger = observer.stopRequested() ? 'emergency' : now >= binding.until ? 'expiry' : null;
    assert.equal(trigger, reason);
    facts.state = 'terminal';
    facts.stop = { reason: trigger, triggeredAt: now, verifiedAt: now + 4120, threeInactive: true, noJobsOrProcesses: true,
      unchangedInvocation: true, successfulExits: true, consumed: true, attempted: true, journalMatched: true,
      lockoutLatched: true, operatorKillLatched: true, stateVerified: true };
    now += 4120;
    publish();
    await state(reason === 'expiry' ? 'Stopped at expiry' : 'Stopped early');
    await expect(start).toBeDisabled(); await expect(stop).toBeDisabled();
    await capture('closed-' + width);
    if (reason === 'emergency') {
      replacePrivate(join(fixture, 'stop.request'), JSON.stringify({ ...binding, issued: facts.stop.triggeredAt - 1 }));
      await page.reload();
      await state('Status unconfirmed');
      await expect(start).toBeDisabled();
    }
    console.log('PASS', reason, width, 'authenticated Start, reload, paired evidence, verified stop, no restart');
  } finally {
    await context.close(); await closeWorker();
  }
}

// Exercise the opt-in built entry path too. A rehearsal must never be
// accepted as paper evidence by this mode. It receives no real inputs.
async function checkUnprovisioned() {
  const privateDir = storageFixture('gelt-observer-custody-'); dirs.push(privateDir);
  const from = Date.UTC(2026, 11, 18, 13, 58), run = token();
  const window = { run, from, until: from + DAY, knownLocalMicros: 3135 };
  const input = join(privateDir, 'observer.json');
  writePrivateNew(input, JSON.stringify({ version: 'gelt-observer-ui/v1', authority: AUTHORITY,
    revision: RELEASE, serviceSecret: secret, window }));
  const bootstrap = token();
  writePrivateNew(join(temp, 'bootstrap.json'), JSON.stringify({
    digest: createHash('sha256').update(bootstrap).digest('hex'), expiresAt: Date.now() + 90000,
  }));
  const original = { ...process.env };
  let group;
  try {
    Object.assign(process.env, { GELT_MODE: 'observer-only', GELT_OBSERVER_CONFIG: input, GELT_BFF_CONFIG: config });
    group = launch();
    assert.equal(group.children.length, 2);
    await ready(group);
    const headers = { Origin: origin, 'Content-Type': 'application/json' };
    const post = (action, data) => fetch(origin + '/api/connection/' + action, {
      method: 'POST', redirect: 'error', headers, body: JSON.stringify(data), signal: AbortSignal.timeout(4000),
    });
    const login = await post('bootstrap', { bootstrap });
    assert.equal(login.status, 200);
    headers.Cookie = login.headers.get('set-cookie').split(';')[0];
    headers['X-Gelt-CSRF'] = (await login.json()).csrf;
    const status = await post('observer-status', {});
    assert.equal(status.status, 200);
    const unknown = await status.json();
    assert.equal(unknown.phase, 'unconfirmed');
    assert.equal(unknown.samples, null);
    assert.equal(unknown.budget, null);
    assert.equal((await post('observer-start', { run })).status, 409);
    assert.equal((await post('initiate', {})).status, 404);
    assert.equal(existsSync(join(privateDir, 'start.request')), false);
    console.log('PASS built owner mode, two guarded roles, unavailable evidence, launch refused');
  } finally {
    await group?.stop();
    process.env = original;
  }
}

try {
  writePrivateNew(config, JSON.stringify({ serviceSecret: secret }));
  web = spawn(process.execPath, ['--import', './scripts/offline-guard.mjs', 'scripts/web.mjs'], {
    cwd: root, env: { ...childEnvironment(), GELT_BFF_CONFIG: config, GELT_OBSERVER_ONLY: '1' }, stdio: ['ignore', 'ignore', 'pipe', 'ipc'],
  });
  web.stderr.on('data', data => { if (String(data).includes('OFFLINE_EGRESS_DENIED')) issues.push('egress denied'); });
  const [ack] = await Promise.race([once(web, 'message'), once(web, 'exit'), wait(30000, [], { ref: false })]);
  assert.equal(ack?.type, 'gelt:web-listening', 'owned loopback listener required');
  browser = await chromium.launch({ executablePath: browserPath, chromiumSandbox: true, headless: true,
    env: { PATH: process.env.PATH, HOME: temp, TZ: 'UTC' } });
  await exercise('expiry', 1360);
  await exercise('emergency', 390);
  await stopWeb();
  await checkUnprovisioned();
  assert.equal(requests.filter(p => p.endsWith('/observer-start')).length, 2);
  assert.equal(requests.filter(p => p.endsWith('/observer-stop')).length, 1);
  assert.deepEqual(issues, []);
  console.log('PASS loopback only, no console errors or warnings, named operations only', [...new Set(requests)].sort());
} finally {
  await browser?.close();
  await closeWorker(); await stopWeb();
  dirs.forEach(d => rmSync(d, { recursive: true, force: true }));
}
