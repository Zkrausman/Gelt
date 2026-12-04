import React, { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it, vi } from 'vitest';
import HistoryPage from '../app/history/page';
import { historyListResponseSchema } from '../../worker/src/history-contract';

// Test-only static presentation state. No viewer session, transport or effects.
const display = vi.hoisted(() => ({ history: null as unknown, call: 0 }));
vi.mock('react', async importOriginal => {
  const React = await importOriginal<typeof import('react')>();
  return {
    ...React,
    useState: (initial: unknown) => {
      if (++display.call === 3) {
        if (initial !== null) throw new Error('History display state seam changed');
        return React.useState(display.history);
      }
      return React.useState(initial);
    },
  };
});

it('exposes the horizontal table as a named focusable region when an empty fictional record list is supplied', () => {
  display.history = historyListResponseSchema.parse({
    version: 'v1', accountHandle: 'h'.repeat(43),
    account: { ACCOUNT: '••••A001', RHS: '••••B002', RHC: '••••C003' },
    items: [], after: 0, limit: 50, hasMore: false,
  });
  display.call = 0;
  // The existing test transform emits classic JSX; Next's app build does not need this.
  vi.stubGlobal('React', React);
  let html: string;
  try { html = renderToStaticMarkup(createElement(HistoryPage)); }
  finally { vi.unstubAllGlobals(); }
  expect(html).toContain('<div role="region" aria-label="Recorded history table" tabindex="0" style="overflow-x:auto"><table>');
  expect(html).toContain('Recorded time (UTC)');
  expect(html).toContain('<tbody></tbody>');
  expect(html).toMatch(/disabled=""[^>]*>Load selected account history/);
  expect(html).not.toContain('Load more history');
});

it('distinguishes repeated timeline actions using current listed row position without exposing record identifiers', () => {
  const account = { ACCOUNT: '••••A001', RHS: '••••B002', RHC: '••••C003' };
  const recordedAt = '2025-02-01T09:00:00.000Z';
  const row = {
    recordedAt, source: 'robinhood-official-mcp', account, route: 'RHS',
    instrumentId: 'FICTIONAL-PANEL', side: 'buy', currency: 'USD',
    requestedQuantity: '0.010', requestedLimitPrice: '1.00', eventCount: 0, executionCount: 0,
  };
  display.history = historyListResponseSchema.parse({
    version: 'v1', accountHandle: 'h'.repeat(43), account,
    items: [
      { ...row, intentId: '00000000-0000-4000-8000-000000000001' },
      { ...row, intentId: '00000000-0000-4000-8000-000000000002' },
    ], after: 0, limit: 50, hasMore: false,
  });
  display.call = 0;
  vi.stubGlobal('React', React);
  const transport = vi.fn(() => { throw new Error('Unexpected transport'); });
  vi.stubGlobal('fetch', transport);
  let html: string;
  try { html = renderToStaticMarkup(createElement(HistoryPage)); }
  finally { vi.unstubAllGlobals(); }
  const rows = [...html.matchAll(/<tr>([\s\S]*?)<\/tr>/g)].slice(1).map(match => match[1]);
  expect(rows).toHaveLength(2);
  rows.forEach((markup, index) => {
    expect(markup).toContain(`aria-label="Open timeline for listed row ${index + 1}, FICTIONAL-PANEL, ${recordedAt} (UTC)"`);
    expect(markup).toMatch(/<button[^>]*disabled=""[^>]*>Open timeline<\/button>/);
    expect(markup).toContain('<td>0.010</td><td>1.00</td><td>USD</td>');
    expect(markup).toContain(`<time dateTime="${recordedAt}">${recordedAt}</time>`);
  });
  expect(html).not.toContain('00000000-0000-4000-8000-000000000001');
  expect(html).not.toContain('00000000-0000-4000-8000-000000000002');
  expect(transport).not.toHaveBeenCalled();
});
