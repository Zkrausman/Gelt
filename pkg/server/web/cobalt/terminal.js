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
function forwardBooks(view) {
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
    const footer = add(card, "div", null, "forward-meta");
    const tripped = book.breaker_state === "TRIPPED";
    add(footer, "span", "Breaker " + book.breaker_state, tripped ? "trip" : "armed");
    add(footer, "span", book.state === "warmup" ? "Warmup" : tripped ? "Halted" : "Active");
    add(footer, "span", book.bars_processed + (book.bars_processed === 1 ? " bar" : " bars"));
    add(footer, "time", "As of " + book.as_of.slice(0, 10) + " UTC").dateTime = book.as_of;
  }
}
