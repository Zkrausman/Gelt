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
