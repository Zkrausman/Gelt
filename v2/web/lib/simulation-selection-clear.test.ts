import { afterEach, expect, it, vi } from 'vitest';
import { recordedSimulationSchema } from '../../worker/src/simulation-view-contract';
import { simulationViewTestFixture } from '../../worker/src/fixtures/simulation-view';
import SimulationWorkspace from '../components/SimulationWorkspace';

// Test-only deterministic state cells for the actual select callback. Effects
// and transport are never invoked; no viewer credentials are supplied.
const hooks = vi.hoisted(() => ({ cursor: 0, cells: [] as unknown[] }));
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
  expect(after.filter(node => node.type === 'option').map(text)).toEqual(['Select a fixture', run.label]);
  expect(transport).not.toHaveBeenCalled();
});
