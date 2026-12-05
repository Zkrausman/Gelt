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

const mixedLibrary = researchListResponse.parse({version:'v1',sessionExpiresAt:3610000,state:'available',items:[
  { evidenceId:'fictional-z',state:'missing' },
  { evidenceId:record.evidence.evidenceId,state:'available' },
  { evidenceId:'fictional-a',state:'corrupt' },
  { evidenceId:'fictional-y',state:'unavailable' },
  { evidenceId:'fictional-b',state:'available' },
]});
const filterControl=(elements: Element[])=>elements.find(n=>n.type==='select'&&n.props['aria-label']==='Filter returned evidence by availability');
const filteredRows=(elements: Element[])=>elements.filter(n=>n.type==='li').map(n=>text(n).split(' Inspect evidence ')[0].trim());
function chooseFilter(value: string) {
  const select=filterControl(render());
  expect(select).toBeDefined();
  (select!.props.onChange as (e: {target:{value:string}})=>void)({target:{value}});
  return render();
}
it('defaults to all, then filters each supplied state locally in original order while retaining total counts', () => {
  const transport=setup(); hooks.cells[1]=mixedLibrary;
  const initial=render(); expect(filterControl(initial)?.props.value).toBe('all');
  expect(filteredRows(initial)).toEqual(['fictional-z — missing',record.evidence.evidenceId+' — available','fictional-a — corrupt','fictional-y — unavailable','fictional-b — available']);
  const before=JSON.stringify(mixedLibrary);
  const cases: Array<[string,string[]]>=[
    ['available',[record.evidence.evidenceId+' — available','fictional-b — available']],
    ['missing',['fictional-z — missing']],['corrupt',['fictional-a — corrupt']],['unavailable',['fictional-y — unavailable']],
  ];
  for (const [state,rows] of cases) {
    const shown=chooseFilter(state);
    expect(filteredRows(shown)).toEqual(rows);
    expect(text(shown.find(n=>n.type==='p'&&text(n).startsWith('Showing ')))).toBe('Showing '+rows.length+' of 5 returned records.');
    const counts=shown.find(n=>typeof n.type==='function'&&typeof n.props.items!=='undefined');
    expect(counts?.props.items).toBe((mixedLibrary as Extract<typeof mixedLibrary,{state:'available'}>).items);
    expect(shown.filter(n=>n.type==='button'&&text(n).startsWith('Inspect evidence')).every(n=>Boolean(n.props.disabled)===(state!=='available'))).toBe(true);
  }
  expect(filteredRows(chooseFilter('all'))).toEqual(filteredRows(initial));
  expect(JSON.stringify(mixedLibrary)).toBe(before);
  expect(read).not.toHaveBeenCalled(); expect(transport).not.toHaveBeenCalled();
});
it('distinguishes a filtered-empty nonempty response and preserves selected detail and disabled access', () => {
  const transport=setup();
  hooks.cells[2]=researchDetailResponse.parse({version:'v1',sessionExpiresAt:3610000,state:'available',record});
  const shown=chooseFilter('missing');
  expect(filteredRows(shown)).toEqual([]);
  expect(text(shown.find(n=>n.type==='p'&&text(n).startsWith('No returned records match')))).toBe('No returned records match this filter. Choose All to show the returned list.');
  expect(shown.some(n=>n.type===EvidenceDetail)).toBe(true);
  expect(hooks.cells[1]).toBe(list);
  expect(read).not.toHaveBeenCalled(); expect(transport).not.toHaveBeenCalled();
  hooks.cells[0]='';
  expect(button(chooseFilter('all'),'Inspect evidence '+record.evidence.evidenceId).props.disabled).toBe(true);
  hooks.cells[1]=null; const cleared=render();
  expect(filterControl(cleared)).toBeUndefined();
});
it('resets to All for a fresh successful library read without changing existing read requests', async () => {
  const transport=setup(); chooseFilter('missing');
  read.mockResolvedValueOnce(mixedLibrary);
  const after=await click('Load research library');
  expect(filterControl(after)?.props.value).toBe('all');
  expect(filteredRows(after)).toHaveLength(5);
  expect(read).toHaveBeenCalledTimes(1);
  expect(read.mock.calls[0][0]).toMatchObject({operation:'research-list'});
  expect(transport).not.toHaveBeenCalled();
});
it('keeps the successful-empty response distinct from a filtered-empty response and retains busy guards', () => {
  const transport=setup();
  hooks.cells[1]=researchListResponse.parse({version:'v1',sessionExpiresAt:3610000,state:'available',items:[]});
  const empty=chooseFilter('corrupt');
  expect(text(empty.find(n=>n.type==='p'&&text(n).startsWith('Showing ')))).toBe('Showing 0 of 0 returned records.');
  expect(empty.some(n=>n.type==='p'&&text(n).startsWith('No returned records match'))).toBe(false);
  expect(filteredRows(empty)).toEqual([]);
  hooks.cells[1]=mixedLibrary; hooks.cells[4]=true;
  const busy=chooseFilter('available');
  expect(busy.filter(n=>n.type==='button'&&text(n).startsWith('Inspect evidence')).every(n=>n.props.disabled===true)).toBe(true);
  expect(read).not.toHaveBeenCalled(); expect(transport).not.toHaveBeenCalled();
});

const outsideNotice = 'The displayed evidence is outside the current returned-list filter. Its detail is retained; choose All to show its listed row.';
const outsideNoticeIn = (elements: Element[]) => elements.some(n => n.type === 'p' && text(n) === outsideNotice);
it('explains retained selected detail when a nonempty filtered list hides its actual returned row', () => {
  const transport = setup();
  hooks.cells[1] = mixedLibrary;
  const detail = researchDetailResponse.parse({version:'v1',sessionExpiresAt:3610000,state:'available',record});
  hooks.cells[2] = detail;
  const initial = render();
  expect(outsideNoticeIn(initial)).toBe(false);
  const hidden = chooseFilter('missing');
  expect(filteredRows(hidden)).toEqual(['fictional-z — missing']);
  expect(outsideNoticeIn(hidden)).toBe(true);
  expect(hidden.some(n=>n.type===EvidenceDetail)).toBe(true);
  expect(hooks.cells[1]).toBe(mixedLibrary);
  expect(hooks.cells[2]).toBe(detail);
  expect(outsideNoticeIn(chooseFilter('available'))).toBe(false);
  expect(outsideNoticeIn(chooseFilter('all'))).toBe(false);
  expect(read).not.toHaveBeenCalled(); expect(transport).not.toHaveBeenCalled();
});
it('does not claim filtering when selected detail is absent from returned list or no detail is displayed', () => {
  const transport = setup();
  hooks.cells[2] = researchDetailResponse.parse({version:'v1',sessionExpiresAt:3610000,state:'available',record});
  hooks.cells[1] = researchListResponse.parse({version:'v1',sessionExpiresAt:3610000,state:'available',items:[{ evidenceId:'different-fictional-id',state:'available' }]});
  expect(outsideNoticeIn(chooseFilter('missing'))).toBe(false);
  hooks.cells[1] = list; hooks.cells[2] = researchDetailResponse.parse({version:'v1',sessionExpiresAt:3610000,state:'missing'});
  expect(outsideNoticeIn(render())).toBe(false);
  hooks.cells[2] = null;
  expect(outsideNoticeIn(render())).toBe(false);
  expect(read).not.toHaveBeenCalled(); expect(transport).not.toHaveBeenCalled();
});
