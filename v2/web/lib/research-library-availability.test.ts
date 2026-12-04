import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { ResearchLibraryAvailability } from '../components/ResearchLibraryAvailability';
import { researchListResponse } from './research-response';

const fictionalNoAvailable = {
  version: 'v1',
  sessionExpiresAt: 1000,
  state: 'available',
  items: [
    { evidenceId: 'fictional-panel-note-a', state: 'missing' },
    { evidenceId: 'fictional-panel-note-b', state: 'corrupt' },
    { evidenceId: 'fictional-panel-note-c', state: 'unavailable' },
  ],
};

describe('research library availability display', () => {
  it('A03/A05 explicitly summarizes a schema-admitted nonempty list with no marked-available items', () => {
    const list = researchListResponse.parse(fictionalNoAvailable);
    expect(list.state).toBe('available');
    if (list.state !== 'available') throw new Error('Unexpected fixture state');
    expect(list.items).toHaveLength(3);
    expect(list.items.filter(item => item.state === 'available')).toHaveLength(0);
    const page = readFileSync(new URL('../app/research/page.tsx', import.meta.url), 'utf8');
    expect(page).toContain('<ResearchLibraryAvailability items={list.items} />');
  });
});

const render = (states: Array<'available' | 'missing' | 'corrupt' | 'unavailable'>) => {
  const parsed = researchListResponse.parse({
    version: 'v1',
    sessionExpiresAt: 1000,
    state: 'available',
    items: states.map((state, i) => ({ evidenceId: `fictional-display-note-${i}`, state })),
  });
  if (parsed.state !== 'available') throw new Error('Unexpected fixture state');
  return renderToStaticMarkup(createElement(ResearchLibraryAvailability, { items: parsed.items }));
};

describe('neutral library list rendering', () => {
  it('A02 retains the successful-empty library wording', () => {
    expect(render([])).toContain('<p>The provisioned research store is empty. No evidence has been imported.</p>');
  });

  it.each(['missing', 'corrupt', 'unavailable'] as const)('A03 distinguishes one %s record from an empty library', state => {
    const html = render([state]);
    expect(html).toContain('1 listed record; none marked available for inspection.');
    expect(html).not.toContain('store is empty');
    expect(html).not.toContain('No evidence has been imported');
  });

  it('A03 explicitly describes a nonempty returned list with no available items', () => {
    const html = render(['missing', 'corrupt', 'unavailable']);
    expect(html).toContain('3 listed records; none marked available for inspection.');
    expect(html).toContain('This returned list is not empty; this summary does not verify the evidence.');
  });

  it.each([
    { states: ['available'] as const, expected: '1 of 1 listed record marked available' },
    { states: ['available', 'missing', 'corrupt', 'unavailable'] as const, expected: '1 of 4 listed records marked available' },
    { states: ['available', 'available', 'missing'] as const, expected: '2 of 3 listed records marked available' },
    { states: ['available', 'available'] as const, expected: '2 of 2 listed records marked available' },
  ])('A04 reports exact marked-available counts: $expected', ({ states, expected }) => {
    const html = render([...states]);
    expect(html).toContain(expected);
    expect(html).toContain('Availability is checked again on selection');
    expect(html).toContain('does not verify the evidence');
    expect(html).not.toMatch(/<(?:button|a|form|input)\b/);
  });

  it('A05 retains the distinct unavailable response shape and the existing inspection conditions', () => {
    const unavailable = researchListResponse.parse({ version: 'v1', sessionExpiresAt: 1000, state: 'unavailable' });
    expect(unavailable).not.toHaveProperty('items');
    const page = readFileSync(new URL('../app/research/page.tsx', import.meta.url), 'utf8');
    expect(page).toContain("{list?.state === 'available' &&");
    expect(page).toContain('disabled={busy || !csrf || item.state !== \'available\'}');
    expect(page).toContain('{item.evidenceId} — {item.state}');
    expect(page).toContain('Missing, corrupt or unavailable artifacts cannot be used as evidence.');
    expect(page).toContain('No valid evidence is shown for this read.');
    expect(page).toContain('The selected artifact could not be displayed.');
  });
});

describe('explicit returned library state counts', () => {
  it.each([
    { state: 'available' as const, counts: 'Available: 1; Missing: 0; Corrupt: 0; Unavailable: 0.' },
    { state: 'missing' as const, counts: 'Available: 0; Missing: 1; Corrupt: 0; Unavailable: 0.' },
    { state: 'corrupt' as const, counts: 'Available: 0; Missing: 0; Corrupt: 1; Unavailable: 0.' },
    { state: 'unavailable' as const, counts: 'Available: 0; Missing: 0; Corrupt: 0; Unavailable: 1.' },
  ])('identifies the $state state and the other zero counts', ({ state, counts }) => {
    const html = render([state]);
    expect(html).toContain('<p>Returned list state counts: ' + counts + '</p>');
    expect(html).not.toMatch(/<(?:button|a|form|input)\b/);
  });

  it('summarizes all four states in fixed order for an uneven mixed list', () => {
    const html = render(['unavailable', 'available', 'missing', 'corrupt', 'available', 'missing', 'missing']);
    expect(html).toContain('2 of 7 listed records marked available for inspection.');
    expect(html).toContain('<p>Returned list state counts: Available: 2; Missing: 3; Corrupt: 1; Unavailable: 1.</p>');
    expect(html).toContain('this summary does not verify the evidence.');
  });

  it('retains the successful-empty message and reports all zero counts', () => {
    const html = render([]);
    expect(html).toContain('<p>The provisioned research store is empty. No evidence has been imported.</p>');
    expect(html).toContain('<p>Returned list state counts: Available: 0; Missing: 0; Corrupt: 0; Unavailable: 0.</p>');
  });

  it('does not mutate the supplied list or infer missing records from a nonempty list with no available entries', () => {
    const parsed = researchListResponse.parse(fictionalNoAvailable);
    if (parsed.state !== 'available') throw new Error('Unexpected fixture state');
    const before = JSON.stringify(parsed.items);
    const html = renderToStaticMarkup(createElement(ResearchLibraryAvailability, { items: parsed.items }));
    expect(html).toContain('<p>Returned list state counts: Available: 0; Missing: 1; Corrupt: 1; Unavailable: 1.</p>');
    expect(html).toContain('This returned list is not empty; this summary does not verify the evidence.');
    expect(JSON.stringify(parsed.items)).toBe(before);
  });
});
