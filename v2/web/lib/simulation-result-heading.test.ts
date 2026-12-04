import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it, vi } from 'vitest';
import SimulationWorkspace from '../components/SimulationWorkspace';
import { simulationViewTestFixture } from '../../worker/src/fixtures/simulation-view';
import { recordedSimulationSchema } from '../../worker/src/simulation-view-contract';

// Test-only SSR state injection for the already-created synthetic fixture.
// No viewer session, transport, effects or real records are used.
const display = vi.hoisted(() => ({ panel: 'results', run: null as unknown, call: 0 }));
vi.mock('react', async importOriginal => {
  const React = await importOriginal<typeof import('react')>();
  return {
    ...React,
    useState: (initial: unknown) => {
      const index = ++display.call;
      if (index === 1) {
        if (initial !== 'run') throw new Error('Panel state seam changed');
        return React.useState(display.panel);
      }
      if (index === 6) {
        if (initial !== null) throw new Error('Recorded detail state seam changed');
        return React.useState(display.run);
      }
      return React.useState(initial);
    },
  };
});

it.each(['orders', 'results'] as const)('renders a subordinate table heading in the populated %s panel', panel => {
  display.panel = panel;
  display.run = recordedSimulationSchema.parse(simulationViewTestFixture().runs[0]);
  display.call = 0;
  const html = renderToStaticMarkup(createElement(SimulationWorkspace));
  const heading = '<h3 id="gelt-mock-executions-heading">Independently observed mock executions</h3>';
  expect(html).toContain('Unit fixture');
  expect(html).toContain(`<h2 id="gelt-recorded-panel-heading" class="font-bold">${panel.toUpperCase()}</h2>`);
  expect(html).toContain(heading);
  expect(html.indexOf('id="gelt-recorded-panel-heading"')).toBeLessThan(html.indexOf(heading));
  expect(html).toContain('<table aria-labelledby="gelt-mock-executions-heading"');
  expect(html.match(/id="gelt-mock-executions-heading"/g)).toHaveLength(1);
  expect(html).toContain('No observed mock fills.');
  expect(html).toMatch(/disabled=""[^>]*>Load recorded runs/);
  expect(html).toContain('RECORDED / SYNTHETIC');
});
