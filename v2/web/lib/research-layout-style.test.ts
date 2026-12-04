import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

const read = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8');
const css = read('../app/research/research.module.css');
const globalCss = read('../app/globals.css');
const layout = read('../app/layout.tsx');
const page = read('../app/research/page.tsx');
const detail = read('../app/research/evidence-detail.tsx');
const basePage = css.match(/^\.page\s*\{([^}]*)\}/m)?.[1] ?? '';

describe('research evidence page source layout (no browser execution)', () => {
  it('S01 retains document flow with shared header before page content', () => {
    const rootRule = globalCss.match(/^html, body\s*\{([^}]*)\}/m)?.[1] ?? '';
    const headerRule = globalCss.match(/^\.gelt-header\s*\{([^}]*)\}/m)?.[1] ?? '';
    expect(rootRule).toContain('min-height: 100%');
    expect(rootRule).not.toMatch(/\boverflow(?:-[xy])?\s*:/);
    expect(headerRule).toContain('flex-wrap: wrap');
    expect(headerRule).not.toMatch(/\bposition\s*:\s*(absolute|fixed)/);
    // Accept either the existing inline header or its separately reviewed client leaf.
    const headerIndex = Math.max(layout.indexOf('<header className="gelt-header">'), layout.indexOf('<WorkspaceNavigation />'));
    expect(headerIndex).toBeGreaterThanOrEqual(0);
    expect(layout.indexOf('<div id="gelt-content"')).toBeGreaterThan(headerIndex);
  });

  it('S02 permits natural page flow instead of a second viewport-height scroll box', () => {
    expect(basePage).not.toBe('');
    expect(basePage).not.toMatch(/(?:^|;)\s*(?:height|overflow(?:-[xy])?)\s*:/);
  });

  it('S03 preserves page sizing and text wrapping', () => {
    for (const rule of ['box-sizing: border-box', 'max-width: 1120px', 'margin: 0 auto', 'padding: 28px', 'overflow-wrap: anywhere']) {
      expect(basePage).toContain(rule);
    }
  });

  it('S04 preserves the result table horizontal region and its focus target', () => {
    expect(detail).toContain("role=\"region\" aria-label=\"Research numeric results\" tabIndex={0} style={{ overflowX: 'auto' }}");
    expect(css).toContain('.page table { border-collapse: collapse; width: 100%; min-width: 640px; }');
  });

  it('S05 retains page and nested keyboard focus outlines', () => {
    expect(page).toContain('<main className={styles.page} tabIndex={0} aria-label="Research evidence workspace">');
    expect(css).toContain('.page :focus-visible { outline: 3px solid #91d5ff; outline-offset: 3px; }');
    expect(css).toContain('.page:focus-visible { outline: 3px solid #91d5ff; outline-offset: -3px; }');
  });

  it('S06 retains the narrow-width padding and wrapping rules', () => {
    expect(css).toContain('.controls { display: flex; flex-wrap: wrap; align-items: end; gap: 12px; }');
    expect(css).toContain('@media (max-width: 600px) { .page { padding: 16px; } .page section { padding: 14px; } .controls { align-items: stretch; flex-direction: column; } }');
  });
});
