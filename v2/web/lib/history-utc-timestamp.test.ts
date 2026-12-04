import { readFileSync } from 'node:fs';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { HistoryUtcTimestamp } from '../components/HistoryUtcTimestamp';

const render = (value: string | null | undefined) =>
  renderToStaticMarkup(createElement(HistoryUtcTimestamp, { value }));

describe('read-only UTC history timestamp presentation', () => {
  it.each([
    '2025-02-01T09:00:00.000Z',
    '2024-02-29T23:59:59.123Z',
    '2025-06-01T00:00:00.001Z',
  ])('preserves the supplied fictional timestamp and its full precision: %s', (value) => {
    expect(render(value)).toBe(`<time dateTime="${value}">${value}</time>`);
  });

  it.each([null, undefined, ''])('does not invent a timestamp for an unavailable value: %s', (value) => {
    expect(render(value)).toBe('<span>Not supplied</span>');
  });

  it('labels both existing history timestamp roles explicitly as UTC', () => {
    const source = readFileSync(new URL('../app/history/page.tsx', import.meta.url), 'utf8');
    expect(source).toContain('<th scope="col">Recorded time (UTC)</th>');
    expect(source).toContain('<td><HistoryUtcTimestamp value={row.recordedAt} /></td>');
    expect(source).toContain('<strong>Sequence {item.sequence}</strong> — Event time (UTC): <HistoryUtcTimestamp value={item.event.occurredAt} />');
  });

  it('preserves existing empty-state labels and sequence-based rendering', () => {
    const source = readFileSync(new URL('../app/history/page.tsx', import.meta.url), 'utf8');
    expect(source).toContain('No ledger records for the currently selected account.');
    expect(source).toContain('No timeline events recorded.');
    expect(source).toContain('Persistent execution timeline — storage sequence order');
    expect(source).toContain('history.items.map((row, index) =>');
    expect(source).toContain('detail.timeline.map(item =>');
    expect(source).toContain('<li key={item.sequence}>');
  });
});
