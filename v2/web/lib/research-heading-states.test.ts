import React, { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it, vi } from 'vitest';
import ResearchPage from '../app/research/page';
import { researchFixture } from '../../worker/src/research-fixture';
import { researchRecordSchema } from '../../worker/src/research-contract';
import { researchDetailResponse, researchListResponse, type ResearchDetailResponse, type ResearchListResponse } from './research-response';

// Test-only static page state; no session, read operation, effect or transport.
const display = vi.hoisted(() => ({ list: null as ResearchListResponse | null, detail: null as ResearchDetailResponse | null, message: null as string | null, call: 0 }));
vi.mock('react', async importOriginal => {
  const React = await importOriginal<typeof import('react')>();
  return {
    ...React,
    useState: (initial: unknown) => {
      const index=++display.call;
      if (index===2) { if(initial!==null) throw new Error('List state seam changed'); return React.useState(display.list); }
      if (index===3) { if(initial!==null) throw new Error('Detail state seam changed'); return React.useState(display.detail); }
      if (index===6 && display.message!==null) {
        if(typeof initial!=='string') throw new Error('Status state seam changed');
        return React.useState(display.message);
      }
      return React.useState(initial);
    },
  };
});
const makeRecord=(title=researchFixture().title) => researchRecordSchema.parse({
  evidence:{...researchFixture(),title},originalSha256:'a'.repeat(64),originalBytes:3000,importedAt:'2026-10-07T00:00:00.000Z',
  geltChecks:{schema:'passed',integrity:'passed',numericComparison:{status:'passed',detail:'Producer numbers compared only.'},scientificReproduction:'not_run'},
});
const list=(items: Array<{ evidenceId:string; state:'available' }>) => researchListResponse.parse({version:'v1',sessionExpiresAt:3610000,state:'available',items});
const listed=list([{evidenceId:makeRecord().evidence.evidenceId,state:'available'}]);
const render=(state: { list?:ResearchListResponse|null; detail?:ResearchDetailResponse|null; message?:string }) => {
  display.list=state.list??null;display.detail=state.detail??null;display.message=state.message??null;display.call=0;
  const transport=vi.fn(() => { throw new Error('Unexpected transport'); });
  vi.stubGlobal('React',React);vi.stubGlobal('fetch',transport);
  let html:string;
  try {html=renderToStaticMarkup(createElement(ResearchPage));}
  finally {vi.unstubAllGlobals();}
  expect(transport).not.toHaveBeenCalled();
  expect(html).toMatch(/disabled=""[^>]*>Load research library/);
  expect(html.match(/<h1>Research evidence<\/h1>/g)).toHaveLength(1);
  return html;
};
const headings=(html:string)=>[...html.matchAll(/<h([1-4])(?:\s[^>]*)?>([^<]*)<\/h\1>/g)].map(m=>[Number(m[1]),m[2]]);
const noArticle=(html:string)=>{
  expect(html).not.toContain('<article aria-label="Research evidence detail">');
  expect(html).not.toContain('Evidence ID:');
  expect(html).not.toContain('Blank evidence title');
};

it('initial unavailable-to-read view has the page heading but no fabricated article heading',()=>{
  const html=render({});
  expect(headings(html)).toEqual([[1,'Research evidence']]);
  noArticle(html);
});
it('successful empty library has its real list heading and no article heading',()=>{
  const html=render({list:list([])});
  expect(headings(html)).toEqual([[1,'Research evidence'],[2,'Imported evidence']]);
  expect(html).toContain('The provisioned research store is empty. No evidence has been imported.');
  noArticle(html);
});
it.each(['missing','corrupt'] as const)('selected %s detail has an explicit state heading but no article heading',state=>{
  const detail=researchDetailResponse.parse({version:'v1',sessionExpiresAt:3610000,state});
  const html=render({list:listed,detail});
  expect(headings(html)).toEqual([[1,'Research evidence'],[2,'Imported evidence'],[2,'Evidence '+state]]);
  expect(html).toContain('Reload the library after local owner review.');
  noArticle(html);
});
it('cleared unavailable detail has the retained recovery status but no stale list or article heading',()=>{
  const message='Research unavailable. No valid evidence is shown for this read. Reload the library after local owner review.';
  // Existing reviewed callback clears list/detail for unavailable; capture the resulting view.
  const html=render({message});
  expect(headings(html)).toEqual([[1,'Research evidence']]);
  expect(html).toContain(message);
  noArticle(html);
});
it.each([
  [makeRecord().evidence.title,makeRecord().evidence.title],
  [' \t','Blank evidence title (no non-whitespace text)'],
])('available article retains complete heading hierarchy for supplied title %j',(title,expected)=>{
  const detail=researchDetailResponse.parse({version:'v1',sessionExpiresAt:3610000,state:'available',record:makeRecord(title)});
  const html=render({list:listed,detail});
  expect(headings(html)).toEqual([
    [1,'Research evidence'],[2,'Imported evidence'],[2,expected],
    [3,'Gelt local checks'],[3,'Producer-reported claims'],[3,'Sources, pins and licenses'],[4,'Data provenance'],
    [3,'Reported output and numeric tolerances'],[3,'Inputs and reproducibility metadata'],[4,'Assumptions'],
    [3,'Recommendation: insufficient_evidence'],[4,'Limitations'],
  ]);
  expect(html).toContain('<article aria-label="Research evidence detail">');
  expect(html).toContain('Evidence ID: synthetic-reference-test.');
});
