import { readFileSync } from 'node:fs';
import { createHash } from 'node:crypto';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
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
    expect(css).toContain('.gelt-brand-logo { display: block; flex: 0 0 auto; width: 72px; height: auto; object-fit: contain; filter: var(--gelt-logo-filter); }');
    expect(css).toContain('html[data-theme="light"] { --gelt-logo-filter: brightness(.68) saturate(.92); }');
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
  it('N13 points the standalone app manifest at the served transparent PNG route without maskable purpose', () => {
    const manifest = readFileSync(new URL('../app/manifest.ts', import.meta.url), 'utf8');
    expect(manifest).toContain("{ src: '/icon.png', sizes: '2048x1152', type: 'image/png', purpose: 'any' }");
    expect(manifest).not.toContain('maskable');
  });
  it('N14 preserves the exact owner-approved transparent PNG bytes', () => {
    const icon = readFileSync(new URL('../app/icon.png', import.meta.url));
    expect(createHash('sha256').update(icon).digest('hex')).toBe('2ed2dc3193cb4939fd7cbc9e2aa004adb619979e1cab9609a6d057c398d7e55f');
  });
});
