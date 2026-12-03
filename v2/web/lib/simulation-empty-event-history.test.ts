import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it, vi } from 'vitest';
import SimulationWorkspace from '../components/SimulationWorkspace';
import { simulationViewTestFixture } from '../../worker/src/fixtures/simulation-view';
import { recordedSimulationSchema, type RecordedSimulation } from '../../worker/src/simulation-view-contract';

// Existing static recorded-detail seam; no viewer session, transport or effects.
const display = vi.hoisted(() => ({ run: null as RecordedSimulation | null, call: 0 }));
vi.mock('react', async importOriginal => {
  const React = await importOriginal<typeof import('react')>();
  return {
    ...React,
    useState: (initial: unknown) => {
      if (++display.call === 6) {
        if (initial !== null) throw new Error('Recorded detail state seam changed');
        return React.useState(display.run);
      }
      return React.useState(initial);
    },
  };
});
const render = (run: RecordedSimulation | null) => {
  display.run = run; display.call = 0;
  return renderToStaticMarkup(createElement(SimulationWorkspace));
};
const empty = 'No recorded events were supplied for this fixture. No event outcome is inferred.';
it('distinguishes a schema-valid zero-event recorded fixture from unavailable details', () => {
  const original = simulationViewTestFixture().runs[0];
  const run = recordedSimulationSchema.parse({ ...original, history: { ...original.history, eventCount: 0, facts: [] } });
  const html = render(run);
  expect(html).toContain('Unit fixture');
  expect(html).toContain(empty);
  expect(html).not.toContain('<ol>');
  expect(html).not.toContain('No recorded fixture details displayed.');
  expect(html).toMatch(/disabled=""[^>]*>Load recorded runs/);
});
it('preserves existing populated event text and order without a false empty label', () => {
  const run = recordedSimulationSchema.parse(simulationViewTestFixture().runs[0]);
  const html = render(run);
  expect(html).toContain('<ol><li>2026-10-12T00:00:00.000Z · UNKNOWN — fenced; no automatic redispatch</li></ol>');
  expect(html).not.toContain(empty);
  expect(html).not.toContain('No recorded fixture details displayed.');
  expect(html).toMatch(/disabled=""[^>]*>Load recorded runs/);
});
it('preserves unavailable detail state without claiming a zero-event recorded fixture', () => {
  const html = render(null);
  expect(html).toContain('No recorded fixture details displayed. Protected data is cleared while loading or unavailable.');
  expect(html).not.toContain(empty);
  expect(html).not.toContain('Unit fixture');
  expect(html).not.toContain('<ol>');
  expect(html).toMatch(/disabled=""[^>]*>Load recorded runs/);
});
