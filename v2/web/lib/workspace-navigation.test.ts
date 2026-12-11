import { readFileSync } from 'node:fs';
import { createHash } from 'node:crypto';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import sharp from 'sharp';
import { describe, expect, it } from 'vitest';
import { NavigationHeader } from '../components/WorkspaceNavigation';

const destinations = [
  ['/', 'Gelt'],
  ['/research', 'Evidence'],
  ['/orders', 'Readiness'],
  ['/simulation', 'Synthetic test results'],
  ['/options-desk', 'Options desk'],
  ['/paper-journal', 'Paper journal'],
  ['/backtest-risk', 'Backtest &amp; Portfolio Risk'],
  ['/payoff-stress', 'Payoff &amp; Stress Grid'],
  ['/history', 'History'],
  ['/connect', 'Owner session'],
] as const;
const render = (pathname: string | null) => renderToStaticMarkup(createElement(NavigationHeader, { pathname }));
const links = (markup: string) => [...markup.matchAll(/<a\b[^>]*>.*?<\/a>/g)].map(match => match[0]);
const current = (markup: string) => links(markup).filter(link => link.includes('aria-current="page"'));

describe('offline shared navigation current-page indication', () => {
  it.each(destinations)('indicates only the matching existing route %s', (path) => {
    const html = render(path);
    expect(current(html)).toHaveLength(1);
    expect(current(html)[0]).toContain(`href="${path}"`);
    expect(links(html)).toHaveLength(destinations.length);
  });
  it.each(['/unknown', '/research-not-a-route', null])('N08 does not falsely indicate an unmatched path %s', path => {
    expect(current(render(path))).toHaveLength(0);
  });
  it('N09 preserves labels, destinations, navigation landmark, and disabled notice', () => {
    const html = render('/history');
    for (const [path, label] of destinations) {
      expect(links(html).some(link => link.includes(`href="${path}"`) && (path === '/' ? link.includes('alt="Gelt"') : link.endsWith(`>${label}</a>`)))).toBe(true);
    }
    expect(html).toContain('<nav aria-label="Gelt navigation">');
    expect(html).toContain('<span class="gelt-disabled">Trading disabled</span>');
  });
  it('N10 uses a persistent non-color current-page decoration distinct from hover', () => {
    const css = readFileSync(new URL('../app/globals.css', import.meta.url), 'utf8');
    expect(current(render('/research'))).toHaveLength(1);
    expect(css).toMatch(/\.gelt-header a\[aria-current="page"\]\s*\{[^}]*text-decoration:\s*underline double;/);
    expect(css).toContain('a:hover { text-decoration: underline; }');
  });
  it('N11 uses a client leaf for the pathname and retains server layout and focus/wrapping rules', () => {
    const component = readFileSync(new URL('../components/WorkspaceNavigation.tsx', import.meta.url), 'utf8');
    const layout = readFileSync(new URL('../app/layout.tsx', import.meta.url), 'utf8');
    const css = readFileSync(new URL('../app/globals.css', import.meta.url), 'utf8');
    expect(component).toMatch(/^'use client';/);
    expect(component).toContain('<NavigationHeader pathname={usePathname()} />');
    expect(layout).not.toContain("'use client'");
    expect(layout).toContain('export const metadata: Metadata');
    expect(layout).toContain('<WorkspaceNavigation />');
    expect(layout).toContain('<a className="gelt-skip" href="#gelt-content">Skip to content</a>');
    expect(layout).toContain('<div id="gelt-content" tabIndex={-1}>{children}</div>');
    expect(css).toContain(':focus-visible { outline: 2px solid var(--amber); outline-offset: 3px; }');
    expect(css).toContain('.gelt-header { display: flex; flex-wrap: wrap;');
    expect(css).toContain('.gelt-header nav { display: flex; flex-wrap: wrap;');
    expect(css).toContain('.gelt-brand-logo { display: block; flex: 0 0 auto; width: 72px; height: auto; object-fit: contain; }');
    expect(css).not.toContain('--gelt-logo-filter');
    const mobileStyles = css.split('@media(max-width: 600px) {')[1]?.split('\n}')[0] ?? '';
    expect(mobileStyles).toContain('.gelt-brand-logo { width: 64px; }');
  });
  it('N12 renders the supplied full-frame logo with preserved aspect ratio and no optimizer transformation', () => {
    const html = render('/');
    const brand = links(html).find(link => link.includes('href="/"'));
    expect(brand).toContain('aria-label="Gelt home"');
    expect(brand).toContain('src="/icon.png"');
    expect(brand).toContain('alt="Gelt"');
    expect(brand).toContain('width="2048"');
    expect(brand).toContain('height="1152"');
    expect(brand).not.toContain('/_next/image');
  });
  it('N13 points the standalone app manifest at a square PNG route without maskable purpose', () => {
    const manifest = readFileSync(new URL('../app/manifest.ts', import.meta.url), 'utf8');
    expect(manifest).toContain("{ src: '/icon-square.png', sizes: '2048x2048', type: 'image/png', purpose: 'any' }");
    expect(manifest).not.toContain('maskable');
  });
  it('N14 preserves the exact owner-approved transparent PNG bytes', () => {
    const icon = readFileSync(new URL('../app/icon.png', import.meta.url));
    expect(createHash('sha256').update(icon).digest('hex')).toBe('2ed2dc3193cb4939fd7cbc9e2aa004adb619979e1cab9609a6d057c398d7e55f');
  });
  it('N15 centers the exact source pixels in a transparent square install icon', async () => {
    const sourcePng = readFileSync(new URL('../app/icon.png', import.meta.url));
    const icon = readFileSync(new URL('../public/icon-square.png', import.meta.url));
    expect([...icon.subarray(0, 8)]).toEqual([137, 80, 78, 71, 13, 10, 26, 10]);
    expect(icon.readUInt32BE(16)).toBe(2048);
    expect(icon.readUInt32BE(20)).toBe(2048);
    expect(createHash('sha256').update(icon).digest('hex')).toBe('db5cf17a919a8148106e7399cb27f6e96c4c60137b8f8297bc7be631d38b6d3e');
    const { data: sourcePixels, info: sourceInfo } = await sharp(sourcePng).ensureAlpha().raw().toBuffer({ resolveWithObject: true });
    const { data: iconPixels, info: iconInfo } = await sharp(icon).ensureAlpha().raw().toBuffer({ resolveWithObject: true });
    expect(sourceInfo.width).toBe(2048);
    expect(sourceInfo.height).toBe(1152);
    expect(sourceInfo.channels).toBe(4);
    expect(iconInfo.width).toBe(sourceInfo.width);
    expect(iconInfo.channels).toBe(4);
    const topPadding = (iconInfo.height - sourceInfo.height) / 2;
    expect(Number.isInteger(topPadding)).toBe(true);
    expect(topPadding).toBe(448);
    const sourceRowBytes = sourceInfo.width * sourceInfo.channels;
    const iconRowBytes = iconInfo.width * iconInfo.channels;
    for (let y = 0; y < sourceInfo.height; y++) {
      const sourceStart = y * sourceRowBytes;
      const iconStart = (y + topPadding) * iconRowBytes;
      expect(iconPixels.subarray(iconStart, iconStart + iconRowBytes).equals(sourcePixels.subarray(sourceStart, sourceStart + sourceRowBytes))).toBe(true);
    }
    const paddingIsTransparent = (startY: number, endY: number) => {
      for (let y = startY; y < endY; y++) {
        const alphaStart = y * iconRowBytes + 3;
        for (let x = 0; x < iconInfo.width; x++) if (iconPixels[alphaStart + x * iconInfo.channels] !== 0) return false;
      }
      return true;
    };
    expect(paddingIsTransparent(0, topPadding)).toBe(true);
    expect(paddingIsTransparent(topPadding + sourceInfo.height, iconInfo.height)).toBe(true);
  });
  it('N16 guards the global stylesheet against CSS filters', () => {
    const css = readFileSync(new URL('../app/globals.css', import.meta.url), 'utf8');
    const cssRules = [...css.matchAll(/([^{}]+)\{([^{}]*)\}/g)];
    expect(cssRules.length).toBeGreaterThan(0);
    expect(cssRules.every(([, , body]) => !/\bfilter\s*:/.test(body ?? ''))).toBe(true);
  });
});
