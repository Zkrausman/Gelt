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
