// Synthetic only. The Go harness supplies an ephemeral local server and a fixture reader.
import { chromium, expect } from '@playwright/test'
const mode = process.argv[2], origin = process.env.ATTENDED_FIXTURE_URL
if (mode !== '--offline-test-only' || !/^http:\/\/127\.0\.0\.1:[0-9]+$/.test(origin)) throw Error('fixture only')
const browser = await chromium.launch({executablePath:'/usr/bin/google-chrome', chromiumSandbox:true,
  args:['--disable-background-networking','--no-proxy-server','--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1']})
try {
  const page = await browser.newPage({serviceWorkers:'block'})
  const problems = []
  page.on('pageerror', error => problems.push(error.message))
  page.on('console', msg => { if (msg.type() === 'error') problems.push(msg.text()) })
  await page.route('**/*', route => {
    if (new URL(route.request().url()).origin === origin) return route.continue()
    problems.push('unexpected destination')
    return route.abort()
  })
  const el = id => page.locator('#' + id)
  await page.goto(origin + '/observer#' + 'b'.repeat(43))
  await expect(el('state')).toHaveText('Ready')
  expect(page.url()).toBe(origin + '/observer')
  await expect(el('start')).toContainText('Start replacement')
  await expect(el('detail')).toContainText('replacement 1 for BTC/USD and ETH/USD')
  await el('start').click()
  await expect(el('state')).toHaveText('Observing')
  await expect(el('count')).toHaveText('1')
  await expect(el('end')).toContainText('2030-01-02 00:00:50')
  for (const asset of ['BTC','ETH']) {
    await expect(el(asset)).toHaveText('$101.25')
    await expect(el(asset+'time')).toContainText('2030-01-01 00:00:50')
  }
  await expect(el('gaps')).toHaveText('0 / 0')
  await page.reload()
  await expect(el('state')).toHaveText('Observing · Degraded')
  await expect(el('gaps')).toHaveText('1 / 1')
  await expect(el('gap')).toHaveText('Last gap · ETH/USD · missing · 2030-01-01 00:05:00 UTC')
  await expect(el('last')).toHaveText('2030-01-01 00:00:50')
  await expect(el('health')).toContainText('Historical pair')
  await expect(el('light')).toHaveAttribute('data-on', 'false')
  await expect(el('count')).toHaveText('1')
  await page.evaluate(() => { document.querySelector('.eyebrow').textContent='GELT / SYNTHETIC TEST ONLY' })
  for (const width of [1360,390]) {
    await page.setViewportSize({width,height:860})
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width)
    if (process.env.GELT_ATTENDED_SHOTS) await page.screenshot({fullPage:true,path:process.env.GELT_ATTENDED_SHOTS+'/synthetic-'+width+'.png'})
  }
  await expect(el('start')).toBeDisabled()
  await el('stop').click()
  await expect(el('state')).toHaveText('Stopped early')
  await expect(el('start')).toBeDisabled()
  expect(problems).toEqual([])
} finally { await browser.close() }
