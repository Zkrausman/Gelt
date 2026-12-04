import React from 'react';
import { afterEach, expect, it, vi } from 'vitest';
import ResearchPage from '../app/research/page';
import { EvidenceDetail } from '../app/research/evidence-detail';
import { researchFixture } from '../../worker/src/research-fixture';
import { researchRecordSchema } from '../../worker/src/research-contract';
import { researchDetailResponse, researchListResponse } from './research-response';

const hooks = vi.hoisted(() => ({ cursor: 0, cells: [] as unknown[] }));
const read = vi.hoisted(() => vi.fn());
vi.mock('../lib/research-requests', async importOriginal => ({
  ...await importOriginal<typeof import('./research-requests')>(), requestResearch: read,
}));
vi.mock('react', async importOriginal => {
  const React = await importOriginal<typeof import('react')>();
  return {
    ...React,
    useState: (initial: unknown) => {
      const index = hooks.cursor++;
      if (!(index in hooks.cells)) hooks.cells[index] = initial;
      return [hooks.cells[index], (value: unknown) => { hooks.cells[index] = value; }];
    },
    useRef: (initial: unknown) => {
      const index = hooks.cursor++;
      if (!(index in hooks.cells)) hooks.cells[index] = { current: initial };
      return hooks.cells[index];
    },
    useEffect: () => { hooks.cursor++; },
  };
});
type Element = { type: unknown; props: { children?: unknown; [key: string]: unknown } };
const nodes = (value: unknown): Element[] => Array.isArray(value) ? value.flatMap(nodes) :
  value && typeof value === 'object' && 'props' in value ? [value as Element, ...nodes((value as Element).props.children)] : [];
const text = (value: unknown): string => Array.isArray(value) ? value.map(text).join('') :
  value && typeof value === 'object' && 'props' in value ? text((value as Element).props.children) :
  typeof value === 'number' || typeof value === 'string' ? String(value) : '';
const render = () => { hooks.cursor=0; return nodes(ResearchPage()); };
const record=researchRecordSchema.parse({ evidence: researchFixture(), originalSha256: 'a'.repeat(64), originalBytes: 3000, importedAt: '2026-10-07T00:00:00.000Z', geltChecks: { schema: 'passed', integrity: 'passed', numericComparison: { status: 'passed', detail: 'Producer numbers compared only.' }, scientificReproduction: 'not_run' } });
const list=researchListResponse.parse({ version:'v1', sessionExpiresAt:3610000, state:'available', items:[{ evidenceId: record.evidence.evidenceId, state:'available' }] });
const button=(elements: Element[], label: string) => elements.find(n => n.type==='button'&&text(n)===label)!;
const status=(elements: Element[]) => text(elements.find(n => n.props.role==='status'));
const links=(elements: Element[]) => elements.filter(n => typeof n.props.href==='string').map(n=>n.props.href);

function setup() {
  hooks.cells=[]; read.mockReset();
  vi.stubGlobal('React',React);
  const transport=vi.fn(() => { throw new Error('Unexpected real transport'); }); vi.stubGlobal('fetch',transport);
  render();
  expect(hooks.cells[0]).toBe(''); expect(hooks.cells[1]).toBeNull(); expect(hooks.cells[2]).toBeNull();
  // Test-only non-secret display state and mocked read seam; no real session,
  // transport or effects. The existing component callback alone is exercised.
  hooks.cells[0]='fixture-display-only';hooks.cells[1]=list;
  return transport;
}
async function click(label:string) {
  const b=button(render(),label);
  expect(b.props.disabled).toBe(false);
  (b.props.onClick as () => void)();
  await new Promise<void>(resolve => setImmediate(resolve));
  return render();
}
afterEach(() => vi.unstubAllGlobals());

it.each(['available','missing','corrupt','unavailable'] as const)('preserves detail-state rendering and appropriate guidance: %s', async state => {
  const transport=setup();
  const response=researchDetailResponse.parse({version:'v1',sessionExpiresAt:3610000,state,...(state==='available'?{record}:{})});
  read.mockResolvedValueOnce(response);
  const after=await click('Inspect evidence '+record.evidence.evidenceId);
  expect(read).toHaveBeenCalledTimes(1);
  expect(read.mock.calls[0][0]).toMatchObject({operation:'research-detail',evidenceId:record.evidence.evidenceId});
  expect(links(after)).toEqual(['/','/history','/connect']);
  expect(transport).not.toHaveBeenCalled();
  expect(hooks.cells[4]).toBe(false);
  if(state==='available'){
    expect(status(after)).toBe('Evidence read complete.');
    expect(after.some(n=>n.type===EvidenceDetail)).toBe(true);
    expect(hooks.cells[1]).toBe(list);
  }else if(state==='unavailable'){
    expect(status(after)).toBe('Research unavailable. No valid evidence is shown for this read. Reload the library after local owner review.');
    expect(hooks.cells[1]).toBeNull();expect(hooks.cells[2]).toBeNull();
    expect(button(after,'Clear evidence').props.disabled).toBe(true);
    expect(after.some(n=>n.type===EvidenceDetail)).toBe(false);
  }else{
    expect(status(after)).toBe('Research '+state+'. No valid evidence is shown for this read.');
    expect(text(after.find(n=>n.props['aria-label']==='Evidence unavailable'))).toContain('Reload the library after local owner review.');
    expect(hooks.cells[1]).toBe(list);
    expect(after.some(n=>n.type===EvidenceDetail)).toBe(false);
  }
});
it('does not change the library-unavailable status or clearing behavior', async () => {
  const transport=setup();
  read.mockResolvedValueOnce(researchListResponse.parse({version:'v1',sessionExpiresAt:3610000,state:'unavailable'}));
  const after=await click('Load research library');
  expect(status(after)).toBe('Research unavailable. No valid evidence is shown for this read.');
  expect(hooks.cells[1]).toBeNull();expect(hooks.cells[2]).toBeNull();
  expect(button(after,'Clear evidence').props.disabled).toBe(true);
  expect(transport).not.toHaveBeenCalled();
});
it('does not replace the existing generic read-failure guidance', async () => {
  const transport=setup(); read.mockRejectedValueOnce(new Error('synthetic failure'));
  const after=await click('Inspect evidence '+record.evidence.evidenceId);
  expect(status(after)).toBe('Protected research read failed. Evidence cleared; retry after checking the local setup.');
  expect(hooks.cells[1]).toBeNull();expect(hooks.cells[2]).toBeNull();expect(hooks.cells[3]).toBeNull();
  expect(transport).not.toHaveBeenCalled();
});
