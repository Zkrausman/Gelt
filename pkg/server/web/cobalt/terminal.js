"use strict";

const links = [...document.querySelectorAll("nav a")];
function navigate() {
  const active = links.find(link => link.hash === location.hash) || links[0];
  for (const link of links) {
    if (link === active) link.setAttribute("aria-current", "page");
    else link.removeAttribute("aria-current");
    document.getElementById(link.hash.slice(1)).hidden = link !== active;
  }
  window.scrollTo(0, 0);
}
window.addEventListener("hashchange", navigate);
window.addEventListener("keydown", event => {
  if (event.target.matches("input,select") || event.altKey || event.ctrlKey || event.metaKey) return;
  if (/^[1-6]$/.test(event.key)) links[event.key - 1].click();
});
navigate();

// Cascade selectors over actual combinations, preserving the selected
// window and fee tier when the next strategy has them.
const charts = [...document.querySelectorAll("#home template")];
const controls = [...document.querySelectorAll("#home select")];
function inspect(preferred) {
  let rows = charts;
  for (const control of controls) {
    const field = control.id;
    const values = [...new Set(rows.map(row => row.dataset[field]))];
    const choice = preferred ? preferred.dataset[field] : control.value;
    control.replaceChildren(...values.map(value => {
      const label = field === "window" ? value.replaceAll("T00:00:00Z", "") : value;
      return new Option(label, value);
    }));
    if (values.includes(choice)) control.value = choice;
    rows = rows.filter(row => row.dataset[field] === control.value);
  }
  const selected = preferred || rows[0];
  document.querySelector("#inspection").replaceChildren(selected.content.cloneNode(true));
}
if (charts.length) {
  inspect(charts[0]);
  for (const control of controls) control.onchange = () => inspect();
  for (const button of document.querySelectorAll("[data-row]")) {
    button.onclick = () => {
      inspect(charts[button.dataset.row]);
      controls[0].focus();
      window.scrollTo(0, 0);
    };
  }
}

const search = document.querySelector("#search");
const gap = document.querySelector("#gap");
if (search) {
  search.oninput = gap.onchange = () => {
    let count = 0;
    for (const paper of document.querySelectorAll("#papers details")) {
      const matches = [...paper.querySelectorAll("code")].some(item => item.textContent === gap.value);
      paper.hidden = (gap.value && !matches) ||
        !paper.textContent.toLowerCase().includes(search.value.toLowerCase().trim());
      if (!paper.hidden) count++;
    }
    document.querySelector("output").textContent = count + (count === 1 ? " paper" : " papers");
  };
}

/* Cobalt ops: barbell forward */
// Loaded in the nonce-bound ops page. The offline viewer has no forward data.
function forwardBooks(view, summaries) {
  const root = document.getElementById("forward-books");
  root.replaceChildren();
  const locked = view?.tier3_locked === true && view.route === "ROUTE_SHADOW_ONLY" &&
    view.owner_btc_floor === "0.000207247";
  for (const [mode, title, allocation] of [
    ["fixed", "Fixed", "$225 / $225 + $50 reserve"],
    ["invvol", "Bounded InvVol", "[$150, $300] + $50 reserve"]
  ]) {
    const book = locked && view[mode];
    const ok = book?.status === "NOT_QUALIFIED" && ["active", "warmup", "breaker_halted"].includes(book.state) &&
      ["ARMED", "TRIPPED"].includes(book.breaker_state) && (book.state === "breaker_halted") === (book.breaker_state === "TRIPPED") &&
      /^\d{4}-\d{2}-\d{2}T00:00:00Z$/.test(book.as_of) && Number.isSafeInteger(book.bars_processed) && book.bars_processed > 0 &&
      /^\d+\.\d{2}$/.test(book.equity_usd) && /^-?\d+\.\d{3}$/.test(book.net_return_pct) && /^\d+\.\d{6}$/.test(book.max_dd_pct);
    const card = add(root, "article", null, ok ? mode : mode + " missing");
    const head = add(card, "div", null, "forward-heading");
    add(head, "h3", title);
    add(head, "span", ok ? book.status : "UNAVAILABLE", "qualification");
    add(card, "small", allocation);
    if (!ok) {
      add(card, "p", "No verified forward receipt.");
      continue;
    }
    const metrics = add(card, "dl");
    function metric(label, value, tone) {
      const field = add(metrics, "div");
      add(field, "dt", label);
      add(field, "dd", value, tone);
    }
    const net = book.net_return_pct;
    const positive = net !== "0.000" && !net.startsWith("-");
    metric("Equity", "$" + book.equity_usd);
    metric("Net return", (positive ? "+" : "") + net + "%", positive ? "gain" : net.startsWith("-") ? "loss" : "");
    metric("Max drawdown", book.max_dd_pct + "%");
    const summary = summaries?.[mode];
    let pill = "Drawdown episodes unavailable";
    if (summary?.count === 0) pill = "0 drawdown episodes";
    else if (Number.isSafeInteger(summary?.count) && summary.count > 0 && /^\d+\.\d{2}$/.test(summary.worst_pct)) {
      pill = summary.count + (summary.count === 1 ? " drawdown episode" : " drawdown episodes") +
        " · Worst " + summary.worst_pct + "%";
    }
    add(card, "span", pill, "episode-pill");
    const footer = add(card, "div", null, "forward-meta");
    const tripped = book.breaker_state === "TRIPPED";
    add(footer, "span", "Breaker " + book.breaker_state, tripped ? "trip" : "armed");
    add(footer, "span", book.state === "warmup" ? "Warmup" : tripped ? "Halted" : "Active");
    add(footer, "span", book.bars_processed + (book.bars_processed === 1 ? " bar" : " bars"));
    add(footer, "time", "As of " + book.as_of.slice(0, 10) + " UTC").dateTime = book.as_of;
  }
}

// Each venue keeps its published 2× rank when the displayed fees change.
function manifestBoard(view) {
  const results = document.getElementById("board-results");
  const note = document.getElementById("board-note");
  const fees = document.getElementById("board-fees");
  const venues = [["coinbase", "Coinbase"], ["alpaca", "Alpaca"]];
  const profiles = new Map([
    ["fixed", "Fixed · 15/25 bp"],
    ["spyscale", "SPY scale · 15/25 bp"],
    ["invvol", "Inverse volatility · 25/25 bp"],
    ["fixed_25bp", "Fixed · 25/25 bp"],
  ]);
  function validScore(score) {
    return Number.isInteger(score?.rank) && score.rank >= 1 && score.rank <= view.rows.length &&
      ["EVALUATED", "FAIL"].includes(score.evaluation) && ["1x", "2x", "3x"].every(tier => {
        const run = score.runs?.[tier];
        return /^-?\d+\.\d{2}$/.test(run?.net_return_pct) && /^\d+\.\d{2}$/.test(run?.max_dd_pct) &&
          /^\d+$/.test(run?.breaker_trips);
      });
  }
  function validPlateau(row) {
    return row.plateau === undefined || ([19, 23].includes(view.rows.length) && !row.conjunction && row.plateau === "26/26" &&
      row.candidate === "barbell500-120d-volcap-invvol" && row.allocator === "invvol" && row.enforce_breaker);
  }
  const ready = view?.status === "AVAILABLE" && view.tier3_locked === true &&
    view.route === "ROUTE_SHADOW_ONLY" && view.qualification === "NOT_QUALIFIED" &&
    view.owner_btc_floor === "0.000207247" && Array.isArray(view.rows) && [7, 9, 11, 15, 19, 23].includes(view.rows.length) &&
    view.rows.filter(row => row?.conjunction === true).length === (view.rows.length === 23 ? 4 : 0) &&
    view.rows.every(row => row?.candidate && validPlateau(row) && profiles.has(row.allocator) && typeof row.enforce_breaker === "boolean" &&
      (row.conjunction === undefined || (row.conjunction === true && ["fixed_25bp", "invvol"].includes(row.allocator))) &&
      venues.every(([key]) => validScore(row.venues?.[key])));
  fees.hidden = !ready;
  document.getElementById("leaderboard").classList.toggle("missing", !ready);
  fees.onclick = null;
  results.replaceChildren();
  if (!ready) {
    note.textContent = "No validated Train+Val comparison available.";
    add(results, "span", "UNAVAILABLE", "badge");
    return;
  }
  note.textContent = view.rows.length + " manifests · Ranks use 2× fees · Trips count days with a breaker event";
  const table = add(results, "table");
  table.setAttribute("aria-label", "Manifest results by venue");
  const head = add(table, "thead");
  const groups = add(head, "tr");
  add(groups, "th", "Compiled manifest").rowSpan = 2;
  const labels = add(head, "tr");
  for (const [key, title] of venues) {
    const group = add(groups, "th", title, key);
    group.colSpan = 4;
    group.scope = "colgroup";
    const rank = add(labels, "th");
    rank.scope = "col";
    add(rank, "span", "Venue · ", "venue-label");
    add(rank, "span", "Rank");
    for (const name of ["Net return", "Max DD", "Trips"]) add(labels, "th", name).scope = "col";
  }
  const rows = add(table, "tbody");
  function render(tier) {
    for (const button of fees.querySelectorAll("button")) {
      button.setAttribute("aria-pressed", String(button.value === tier));
    }
    rows.replaceChildren();
    for (const row of view.rows) {
      const tr = add(rows, "tr");
      const label = add(tr, "th", row.candidate);
      label.scope = "row";
      add(label, "br");
      if (row.conjunction) {
        add(label, "small", "Signed variance + VolCap");
        add(label, "br");
      }
      add(label, "small", profiles.get(row.allocator) + " base crypto fees");
      if (row.plateau) {
        add(label, "br");
        add(label, "span", "Plateau · 26/26 neighbors", "badge");
      }
      if (!row.enforce_breaker) add(label, "span", "Audit only", "alert");
      for (const [key, title] of venues) {
        const score = row.venues[key];
        const run = score.runs[tier];
        const rank = add(tr, "td", null, key);
        add(rank, "span", title, "venue");
        add(rank, "strong", "#" + score.rank);
        if (score.evaluation === "FAIL") add(rank, "span", "FAIL", "alert");
        const net = run.net_return_pct;
        const gain = !net.startsWith("-") && net !== "0.00";
        add(tr, "td", (gain ? "+" : "") + net + "%", gain ? "gain" : net.startsWith("-") ? "loss" : "");
        add(tr, "td", run.max_dd_pct + "%");
        add(tr, "td", run.breaker_trips, run.breaker_trips === "0" ? "" : "alert");
      }
    }
  }
  render(fees.querySelector('[aria-pressed="true"]').value);
  fees.onclick = event => {
    if (event.target.matches("button")) render(event.target.value);
  };
}

// Never infer eligibility from candidate counts.
function optionsAudit(view) {
  const results = document.getElementById("audit-results");
  const terms = document.getElementById("audit-terms");
  const roots = ["SPY", "QQQ", "IBIT"];
  const count = n => Number.isSafeInteger(n) && n >= 0;
  const decimal = v => typeof v === "string" && /^\d+\.\d{2}$/.test(v);
  function valid(row) {
    if (!row || !count(row.rejected_stale) || !count(row.eligible_debit_pairs) || !count(row.eligible_credit_pairs)) return false;
    const median = row.median_spread_drag_bps;
    const p90 = row.p90_spread_drag_bps;
    return (median === null && p90 === null) || (decimal(median) && decimal(p90));
  }
  results.replaceChildren();
  if (view?.status !== "AVAILABLE" || view.tier3_locked !== true || view.route !== "ROUTE_SHADOW_ONLY" ||
      view.qualification !== "NOT_QUALIFIED" || view.options_live_unlock_usd !== "2500.00" ||
      view.feed !== "indicative" || view.disclaimer !== "Indicative != OPRA" ||
      !["VERIFIED_STANDARD_CONTRACTS", "UNVERIFIED_CONTRACT_TERMS"].includes(view.contract_terms_status) ||
      !count(view.captures) || !view.captures || !roots.every(name => valid(view.roots?.[name]))) {
    terms.className = "absent";
    terms.textContent = "UNAVAILABLE";
    add(results, "p", "No validated options corpus audit available.");
    return;
  }
  terms.className = view.contract_terms_status === "VERIFIED_STANDARD_CONTRACTS" ? "verified" : "caution";
  terms.textContent = view.contract_terms_status;
  const table = add(results, "table");
  add(table, "caption", view.captures + (view.captures === 1 ? " capture" : " captures") +
    " · Spread drag (bps) · Eligible pairs ≤ $250");
  const head = add(add(table, "thead"), "tr");
  for (const label of ["Root", "Median", "P90", "Stale", "Debit", "Credit"]) {
    const th = add(head, "th", label);
    th.scope = "col";
    if (label === "Stale") th.title = "Rejected stale quotes";
  }
  const body = add(table, "tbody");
  for (const name of roots) {
    const row = view.roots[name];
    const tr = add(body, "tr");
    add(tr, "th", name).scope = "row";
    for (const value of [row.median_spread_drag_bps, row.p90_spread_drag_bps]) {
      const cell = add(tr, "td", value ?? "—");
      if (value === null) cell.setAttribute("aria-label", "Unavailable");
    }
    add(tr, "td", row.rejected_stale, row.rejected_stale ? "caution" : "");
    add(tr, "td", row.eligible_debit_pairs);
    add(tr, "td", row.eligible_credit_pairs);
  }
}
