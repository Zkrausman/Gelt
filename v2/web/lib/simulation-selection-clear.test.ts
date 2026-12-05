import { afterEach, expect, it, vi } from 'vitest';
import { recordedSimulationSchema, simulationListSchema, simulationDetailSchema } from '../../worker/src/simulation-view-contract';
import { simulationViewTestFixture } from '../../worker/src/fixtures/simulation-view';
import SimulationWorkspace from '../components/SimulationWorkspace';

// Test-only deterministic state cells for the actual select callback. Effects
// and transport are never invoked; no viewer credentials are supplied.
const hooks = vi.hoisted(() => ({ cursor: 0, cells: [] as unknown[] }));
const read = vi.hoisted(() => vi.fn());
vi.mock('../lib/simulation-requests', async importOriginal => ({
  ...await importOriginal<typeof import('./simulation-requests')>(), requestSimulation: read,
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
const render = () => { hooks.cursor = 0; return nodes(SimulationWorkspace()); };
afterEach(() => vi.unstubAllGlobals());

it.each([
  ['Recorded mock facts loaded. This is a scripted fixture, not an autonomous agent run.', false, true],
  ['Reading protected recorded fixture…', true, false],
  ['Recorded fixture unavailable. No result inferred.', false, false],
] as const)('clearing the selected fixture replaces the prior status: %s', (prior, busy, populated) => {
  const transport = vi.fn(() => { throw new Error('Unexpected transport'); });
  vi.stubGlobal('fetch', transport);
  hooks.cells = [];
  render();
  const run = recordedSimulationSchema.parse(simulationViewTestFixture().runs[0]);
  // The exact component's state layout; all effects remain suppressed and the
  // signed-in display flag is test-only, never backed by credentials.
  expect(hooks.cells[4]).toBe(false);
  expect(hooks.cells[6]).toEqual([]);
  expect(hooks.cells[8]).toBeNull();
  expect(hooks.cells[10]).toBe('Open a viewer session to inspect recorded simulation.');
  hooks.cells[4] = true;
  hooks.cells[5] = busy;
  hooks.cells[6] = [{ id: run.id, label: run.label }];
  hooks.cells[7] = run.id;
  hooks.cells[8] = populated ? run : null;
  hooks.cells[10] = prior;
  const before = render();
  const select = before.find(node => node.type === 'select')!;
  expect(select.props.disabled).toBe(false);
  expect(select.props.value).toBe(run.id);
  expect(text(before.find(node => node.props.role === 'status'))).toBe(prior);
  (select.props.onChange as (event: { target: { value: string } }) => void)({ target: { value: '' } });
  const after = render();
  expect(text(after.find(node => node.props.role === 'status'))).toBe('No recorded fixture selected. Choose a recorded fixture to inspect. No result inferred.');
  expect(after.find(node => node.type === 'select')?.props.value).toBe('');
  expect(after.find(node => node.type === 'section')?.props['aria-busy']).toBe(false);
  expect(text(after.find(node => node.type === 'section'))).toContain('No recorded fixture details displayed.');
  expect(text(after.find(node => node.type === 'section'))).not.toContain(run.label);
  expect(after.filter(node => node.type === 'option').map(text)).toEqual(['Select a fixture', run.label + ' — ' + run.id]);
  expect(transport).not.toHaveBeenCalled();
});

it('distinguishes duplicate supplied labels without changing stable values or list order', () => {
  const transport = vi.fn(() => { throw new Error('Unexpected transport'); });
  vi.stubGlobal('fetch', transport);
  read.mockReset(); hooks.cells = []; render();
  const result = simulationListSchema.parse({ version:'v1', sessionExpiresAt:3610000, state:'available', items:[
    { id:'recorded-z', label:'Fictional fixture' },
    { id:'recorded-a', label:'Fictional fixture' },
    { id:'recorded-middle', label:'  Another fixture  ' },
  ] });
  const before = JSON.stringify(result.items);
  hooks.cells[4]=true; hooks.cells[6]=result.items; hooks.cells[7]='recorded-a';
  const shown=render();
  const options=shown.filter(n=>n.type==='option');
  expect(options.map(text)).toEqual(['Select a fixture','Fictional fixture — recorded-z','Fictional fixture — recorded-a','  Another fixture   — recorded-middle']);
  expect(options.map(n=>n.props.value)).toEqual(['','recorded-z','recorded-a','recorded-middle']);
  expect(shown.find(n=>n.type==='select')?.props.value).toBe('recorded-a');
  expect(shown.find(n=>n.type==='select')?.props.disabled).toBe(false);
  expect(JSON.stringify(result.items)).toBe(before);
  hooks.cells[4]=false;
  expect(render().find(n=>n.type==='select')?.props.disabled).toBe(true);
  hooks.cells[4]=true; hooks.cells[6]=[];
  expect(render().find(n=>n.type==='select')?.props.disabled).toBe(true);
  expect(read).not.toHaveBeenCalled(); expect(transport).not.toHaveBeenCalled();
});

it('passes the distinct selected ID, not the display label, to the existing mocked detail read', async () => {
  const transport = vi.fn(() => { throw new Error('Unexpected transport'); });
  vi.stubGlobal('fetch', transport); read.mockReset(); hooks.cells=[]; render();
  const original=simulationViewTestFixture().runs[0];
  const run=recordedSimulationSchema.parse({...original,id:'recorded-second',label:'Fictional duplicate'});
  const items=simulationListSchema.parse({version:'v1',sessionExpiresAt:3610000,state:'available',items:[
    {id:'recorded-first',label:'Fictional duplicate'}, {id:run.id,label:'Fictional duplicate'},
  ]}).items;
  // Test-only non-secret state; the actual request function is mocked.
  (hooks.cells[2] as {current:string}).current='fixture-display-only';
  hooks.cells[4]=true;hooks.cells[6]=items;hooks.cells[7]='recorded-first';
  read.mockResolvedValueOnce(simulationDetailSchema.parse({version:'v1',sessionExpiresAt:3610000,state:'available',run}));
  const before=render(), select=before.find(n=>n.type==='select')!;
  const option=before.find(n=>n.type==='option'&&n.props.value===run.id)!;
  expect(text(option)).toBe('Fictional duplicate — recorded-second');
  (select.props.onChange as (event:{target:{value:string}})=>void)({target:{value:String(option.props.value)}});
  await new Promise<void>(resolve=>setImmediate(resolve));
  expect(read).toHaveBeenCalledTimes(1);
  expect(read.mock.calls[0][0]).toMatchObject({operation:'simulation-detail',runId:run.id});
  const after=render();
  expect(after.find(n=>n.type==='select')?.props.value).toBe(run.id);
  expect(hooks.cells[8]).toEqual(run);
  expect(transport).not.toHaveBeenCalled();
});
