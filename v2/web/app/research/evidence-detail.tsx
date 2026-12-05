import React from 'react';
import type { ResearchRecord } from '../../../worker/src/research-contract';

const INPUT_PREVIEW_LIMIT = 12;
const INPUT_DISCLOSURE_RANGE_SIZE = 32;

function InputValues({ name, values }: { name: string; values: readonly number[] }) {
  const count = values.length;
  // The admitted record schema requires at least one value. Keep a defensive
  // rendering distinction between absence and a supplied numeric zero.
  if (count === 0) return <dd><p>0 supplied values. No values supplied; no numeric observation is inferred.</p></dd>;
  if (count <= INPUT_PREVIEW_LIMIT) return <dd>
    <p>{`${count} supplied value${count === 1 ? '' : 's'}; all shown in original order.`}</p>
    <p>{values.join(', ')}</p>
  </dd>;

  const additional = count - INPUT_PREVIEW_LIMIT;
  return <dd>
    <p>{`Showing first ${INPUT_PREVIEW_LIMIT} of ${count} supplied values in original order.`}</p>
    <p>{values.slice(0, INPUT_PREVIEW_LIMIT).join(', ')}</p>
    <details>
      <summary>{`${name}: full sequence (${count} supplied values; ${additional} additional beyond preview)`}</summary>
      <p>{`All ${count} supplied values in original order (includes preview).`}</p>
      {Array.from({ length: Math.ceil(count / INPUT_DISCLOSURE_RANGE_SIZE) }, (_, i) => {
        const start = i * INPUT_DISCLOSURE_RANGE_SIZE;
        const end = Math.min(start + INPUT_DISCLOSURE_RANGE_SIZE, count);
        const label = start + 1 === end ? 'Position ' + end : 'Positions ' + (start + 1) + '–' + end;
        return <p key={start}><strong>{label}:</strong> {values.slice(start, end).join(', ')}</p>;
      })}
    </details>
  </dd>;
}


// Citation fields can be schema-valid yet contain only whitespace.
function citationText(value: string): string {
  return value.trim() ? value : 'Blank (no non-whitespace text)';
}

export function EvidenceDetail({ record }: { record: ResearchRecord }) {
  const e = record.evidence;
  return <article aria-label="Research evidence detail">
    <header><h2>{e.title.trim() ? e.title : 'Blank evidence title (no non-whitespace text)'}</h2><p>Reference computation / non-market evidence</p><p>Evidence ID: {e.evidenceId}. Produced (UTC): <time dateTime={e.createdAt}>{e.createdAt}</time>. Imported (UTC): <time dateTime={record.importedAt}>{record.importedAt}</time>.</p></header>
    <section aria-labelledby="local-checks"><h3 id="local-checks">Gelt local checks</h3>
      <p>Schema: {record.geltChecks.schema}. Stored original-byte integrity: {record.geltChecks.integrity}.</p>
      <p>Numeric comparison: {record.geltChecks.numericComparison.status}. {record.geltChecks.numericComparison.detail}</p>
      <p>Independent scientific reproduction: {record.geltChecks.scientificReproduction}.</p>
      <p>These checks do not verify source authenticity, inner input/output hashes, dependency installation, producer execution, or investment performance.</p>
      <p>Original SHA-256: {record.originalSha256}. Original bytes: {record.originalBytes}.</p>
    </section>
    <section aria-labelledby="producer-claims"><h3 id="producer-claims">Producer-reported claims</h3>
      <p>Reported by the artifact producer. Separate from Gelt’s local checks; passed claims are not independent verification.</p>
      <dl>{Object.entries(e.producerClaims).map(([name, stage]) => <div key={name}><dt>{name}: {stage.status}</dt><dd>{stage.detail.trim() ? stage.detail : 'Blank (no non-whitespace explanation)'}</dd></div>)}</dl>
    </section>
    <section aria-labelledby="source-pins"><h3 id="source-pins">Sources, pins and licenses</h3>
      <p>Source identifiers below are inert text. Gelt has not fetched or executed them.</p>
      <dl>{Object.entries(e.source).map(([name, source]) => <div key={name}><dt>{name}: {citationText(source.title)}</dt><dd>{citationText(source.identifier)}</dd><dd>License: {citationText(source.license)}</dd>{'commit' in source && <dd>Commit: {source.commit}</dd>}</div>)}</dl>
      <h4>Data provenance</h4><ul>{e.provenance.data.map((source, i) => <li key={i}>{citationText(source.title)}: {citationText(source.identifier)}. License: {citationText(source.license)}</li>)}</ul>
    </section>
    <section aria-labelledby="actual-results"><h3 id="actual-results">Reported output and numeric tolerances</h3>
      <p>Actual and expected values both come from the artifact. When both original tolerances are mathematically zero, local comparison uses exact original decimal values. Otherwise it uses the approximate finite-number formula |actual − expected| ≤ absolute tolerance + relative tolerance × |expected|.</p>
      <p>The table shows decoded numbers, which may round or underflow, including tolerances. Identical displayed values can therefore fail the exact comparison. See Gelt local checks for the comparison counts and basis.</p>
      <div role="region" aria-label="Research numeric results" tabIndex={0} style={{ overflowX: 'auto' }}><table><thead><tr>{['Result', 'Actual', 'Expected', 'Absolute tolerance', 'Relative tolerance'].map(x => <th scope="col" key={x}>{x}</th>)}</tr></thead><tbody>{e.results.map((row, i) => <tr key={i}><th scope="row">{row.name.trim() ? row.name : `Blank result name (listed row ${i + 1})`}</th><td>{row.actual}</td><td>{row.expected}</td><td>{row.absoluteTolerance}</td><td>{row.relativeTolerance}</td></tr>)}</tbody></table></div>
    </section>
    <section aria-labelledby="inputs-runtime"><h3 id="inputs-runtime">Inputs and reproducibility metadata</h3>
      <p>Adapter: {e.provenance.adapterVersion.trim() ? e.provenance.adapterVersion : 'Blank adapter version (no non-whitespace text)'}. Runtime: {e.provenance.runtime.trim() ? e.provenance.runtime : 'Blank runtime (no non-whitespace text)'}. Seed: {e.provenance.seed}.</p>
      <p>Producer input SHA-256: {e.provenance.inputSha256}</p><p>Producer output SHA-256: {e.provenance.outputSha256}</p>
      <p>Dependency lock SHA-256: {e.dependencyLock.sha256}</p>
      <ul>{e.dependencyLock.packages.map((p, i) => <li key={i}>{p.name.trim() ? p.name : `Blank package name (listed item ${i + 1})`}: {p.version.trim() ? p.version : 'Blank package version (no non-whitespace text)'}</li>)}</ul>
      <p>Input sequences show decoded numbers, which may round or underflow. Exact original numeric text is not preserved in this display; a displayed zero does not establish that the original token was zero.</p>
      <dl>{e.inputs.map((input, i) => {
        const name = input.name.trim() ? input.name : `Blank input name (listed item ${i + 1}; no non-whitespace text)`;
        const units = input.units.trim() ? input.units : 'Blank measurement unit (no non-whitespace text)';
        return <div key={i}><dt>{name} ({units})</dt><InputValues name={name} values={input.values} /></div>;
      })}</dl>
      <h4>Assumptions</h4><ul>{e.provenance.assumptions.map((x, i) => <li key={i}>{x.trim() ? x : `Blank assumption (listed item ${i + 1})`}</li>)}</ul>
    </section>
    <section aria-labelledby="recommendation"><h3 id="recommendation">Recommendation: {e.recommendation.decision}</h3>
      <p>Promotion allowed: false. Historical evaluation, shadow observation and cost evaluation: not_run.</p>
      <ul>{e.recommendation.reasons.map((x, i) => <li key={i}>{x.trim() ? x : `Blank recommendation reason (listed item ${i + 1})`}</li>)}</ul>
      <h4>Limitations</h4><ul>{e.limitations.map((x, i) => <li key={i}>{x.trim() ? x : `Blank limitation (listed item ${i + 1})`}</li>)}</ul>
      <p>This reference computation does not establish a trading strategy, market edge, broker execution, or permission to activate one.</p>
    </section>
  </article>;
}
