import { readFileSync } from 'node:fs';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it } from 'vitest';
import SimulationWorkspace from '../components/SimulationWorkspace';

const css = readFileSync(new URL('../app/globals.css', import.meta.url), 'utf8');
const scopedRule = (selector: string) => {
  const escaped = selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  return css.match(new RegExp('^' + escaped + '\\s*\\{([^}]*)\\}', 'm'))?.[1] ?? '';
};
const color = (variable: string) => {
  const value = scopedRule(':root').match(new RegExp('--' + variable + ':\\s*(#[0-9a-f]{6})', 'i'))?.[1];
  if (!value) throw new Error('Expected color token: ' + variable);
  return value;
};
// WCAG relative sRGB luminance and contrast for the scoped opaque colors.
function luminance(hex: string) {
  const values = [1, 3, 5].map(index => parseInt(hex.slice(index, index + 2), 16) / 255)
    .map(value => value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4);
  return values[0] * 0.2126 + values[1] * 0.7152 + values[2] * 0.0722;
}
function contrast(a: string, b: string) {
  const [low, high] = [luminance(a), luminance(b)].sort((x, y) => x - y);
  return (high + 0.05) / (low + 0.05);
}
it('uses a scoped panel button boundary at least 3:1 against the fill and surrounding page', () => {
  const border = scopedRule('.gelt-panels button').match(/border-color:\s*(#[0-9a-f]{6})/i)?.[1];
  expect(border).toBeDefined();
  for (const background of ['panel-2', 'bg']) expect(contrast(border!, color(background))).toBeGreaterThanOrEqual(3);
  expect(scopedRule('button, input, select')).toContain('font: inherit');
  expect(css).toContain('border: 1px solid var(--border)');
});
it('uses an additional non-color underline only for the selected panel', () => {
  const selected = scopedRule('.gelt-panels button[aria-pressed="true"]');
  expect(selected).toContain('text-decoration: underline double');
  expect(selected).toContain('text-underline-offset: .2em');
  expect(selected).toContain('border-color: var(--amber)');
  expect(contrast(color('amber'), color('panel-2'))).toBeGreaterThanOrEqual(3);
  expect(scopedRule('.gelt-panels button')).not.toContain('text-decoration');
  expect(scopedRule(':focus-visible')).toContain('outline: 2px solid var(--amber)');
});
it('preserves six panel labels, one selected state and disabled protected loading in static rendering', () => {
  const html = renderToStaticMarkup(createElement(SimulationWorkspace));
  const nav = html.match(/<nav aria-label="Simulation panels"[^>]*>([\s\S]*?)<\/nav>/)?.[1];
  expect(nav).toBeDefined();
  expect([...nav!.matchAll(/<button[^>]*>([^<]*)<\/button>/g)].map(match => match[1])).toEqual(['run','paper','data','decision','orders','results']);
  expect(nav!.match(/aria-pressed="true"/g)).toHaveLength(1);
  expect(nav).toContain('aria-pressed="true">run</button>');
  expect(html).toMatch(/disabled=""[^>]*>Load recorded runs/);
});
