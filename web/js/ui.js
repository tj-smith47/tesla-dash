import { reason, state } from "./core.js";
import { t } from "./lang.js";

// The component kit. Each function builds one kind of control and returns its
// node, so a control looks and behaves the same wherever it is used.

// Builds an element from markup and appends children to it. Text that comes
// from data belongs in a child, where it cannot turn into markup.
export function el(html, ...children) {
  const t = document.createElement("template");
  t.innerHTML = html.trim();
  const node = t.content.firstChild;
  node.append(...children);
  return node;
}

// --- text -------------------------------------------------------------------

export function heading(text) { return el(`<div class="section mono dim"></div>`, text); }
export function empty(text) { return el(`<p class="empty"></p>`, text); }

// The line under a control that reports how a request went.
export function statusLine(text = "") { return el(`<p class="mono dim" role="status"></p>`, text); }
export function say(status, text, bad) {
  status.className = bad ? "mono bad" : "mono dim";
  status.textContent = text;
}

// --- figures ----------------------------------------------------------------

export function stats(...cells) { return el(`<div class="stats"></div>`, ...cells); }
export function stat(label, value, note, wide) {
  return el(`<div class="stat${wide ? " wide" : ""}"></div>`, el(`<span class="mono dim"></span>`, label), el(`<b></b>`, value), el(`<span class="dim"></span>`, note || ""));
}
// A line over points given as shares, from 0 to 1, of the width and height.
export function sparkline(points, color, label) {
  const line = points.map(([x, y]) => (x * 300).toFixed(1) + "," + (34 - y * 32).toFixed(1)).join(" ");
  const svg = el(`<svg class="spark" viewBox="0 0 300 36" preserveAspectRatio="none" role="img"><polyline fill="none" stroke="${color}" stroke-width="1.5" vector-effect="non-scaling-stroke" points="${line}"/></svg>`);
  svg.setAttribute("aria-label", label);
  return svg;
}
// A line with what it shows above it and its range below.
export function chart(title, line, note) {
  return el(`<div class="stat wide"></div>`, el(`<span class="mono dim"></span>`, title), line, el(`<span class="dim"></span>`, note));
}

// --- list rows --------------------------------------------------------------

export function rowText(main, ...notes) {
  return el(`<span class="stop-main"></span>`, el(`<span class="stop-name"></span>`, main), ...notes.map((n) => el(`<span class="mono dim"></span>`, n)));
}
export function row(main, ...notes) { return el(`<div class="stop"></div>`, rowText(main, ...notes)); }
export function rowButton(onClick, main, ...notes) {
  const b = el(`<button class="stop"></button>`, rowText(main, ...notes));
  if (onClick) b.addEventListener("click", onClick);
  return b;
}
export function marker() { return el(`<span class="marker"><i></i></span>`); }
// A row for a spot on the map, with the same dot the map draws there.
export function spotRow(onClick, main, ...notes) {
  const b = rowButton(onClick, main, ...notes);
  b.prepend(marker());
  return b;
}
// One entry of a list of search results.
export function result(name, detail, onClick) {
  const b = el(`<button class="result" role="option"></button>`, el(`<b></b>`, name), el(`<span></span>`, detail));
  b.addEventListener("click", onClick);
  return b;
}

// --- buttons ----------------------------------------------------------------

export function chip(label, onClick, kind) {
  const b = el(`<button class="chip${kind ? " " + kind : ""}"></button>`, label);
  b.addEventListener("click", onClick);
  return b;
}
export function chipRow(buttons) { return el(`<div class="plan-actions"></div>`, ...buttons); }

export function download(label, href, name) { return Object.assign(el(`<a class="chip export"></a>`, label), { href, download: name }); }

const ICONS = {
  up: '<path d="M3 10 L8 5 L13 10"/>',
  down: '<path d="M3 6 L8 11 L13 6"/>',
  remove: '<path d="M3 3 L13 13 M13 3 L3 13"/>',
};
export function iconButton(kind, label, onClick) {
  const b = el(`<button class="icon"><svg aria-hidden="true" width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round">${ICONS[kind]}</svg></button>`);
  b.setAttribute("aria-label", label);
  b.addEventListener("click", onClick);
  return b;
}

// --- controls ---------------------------------------------------------------

// Controls that stay folded away until asked for.
export function more(summary, ...nodes) {
  return el(`<details class="more"></details>`, el(`<summary class="mono dim"></summary>`, summary), ...nodes);
}

// The same, for what has to be fetched: load gives the nodes, and runs when
// it is opened. After a failure, opening it again asks again.
export function moreFrom(summary, load) {
  const box = el(`<div></div>`), node = more(summary, box);
  let loaded = false;
  node.addEventListener("toggle", async () => {
    if (!node.open || loaded) return;
    loaded = true;
    box.replaceChildren(empty(t("common.loading")));
    try { box.replaceChildren(...await load()); } catch (err) {
      loaded = false;
      box.replaceChildren(empty(reason(err)));
    }
  });
  return node;
}

// Fills a box with a list that can be thousands of rows long: a part of it
// now, and the next part each time the reader gets to the end. rows is a
// generator that adds one row to the box between two yields. A list drawn
// again under the same name comes back as long as it had become.
const PART = 60;
export function inParts(box, rows, name) {
  const end = el(`<div aria-hidden="true"></div>`);
  let drawn = 0;
  const watch = new IntersectionObserver((seen) => {
    if (!end.isConnected) watch.disconnect(); else if (seen.some((s) => s.isIntersecting)) draw(drawn + PART);
  });
  const draw = (until) => {
    end.remove();
    // Observing it anew reports on it again when it is still in view.
    watch.unobserve(end);
    while (drawn < until) {
      if (rows.next().done) return watch.disconnect();
      drawn++;
    }
    if (name) state.reach[name] = drawn;
    box.append(end);
    watch.observe(end);
  };
  draw((name && state.reach[name]) || PART);
}

// A name on the left and a value or control on the right. A control with an
// id gets the name as its label.
export function pick(label, control) {
  return el(`<div class="pick"></div>`, el(control.id ? `<label for="${control.id}"></label>` : `<span></span>`, label), control);
}

// onChange gets the wanted position and resolves to the one to show, or to
// nothing when the switch should stay as it is.
export function switchRow(label, on, onChange) {
  const b = el(`<button class="switch" role="switch"></button>`);
  b.setAttribute("aria-label", label);
  b.setAttribute("aria-checked", !!on);
  b.addEventListener("click", async () => {
    const now = await onChange(b.getAttribute("aria-checked") !== "true");
    if (now !== undefined) b.setAttribute("aria-checked", now);
  });
  return pick(label, b);
}

// options are pairs of value and name.
export function selectRow(label, options, value, onChange, id) {
  const select = el(`<select id="${id}"></select>`, ...options.map(([v, name]) => new Option(name, v, false, v === value)));
  select.addEventListener("change", () => onChange(select.value));
  return pick(label, select);
}

// attrs are the input's own properties, its id among them. When onChange
// fails the input is marked as not valid.
export function inputRow(label, attrs, onChange) {
  const input = Object.assign(el(`<input>`), attrs);
  input.addEventListener("change", () => onChange(input.value.trim()).then(() => input.setCustomValidity(""), () => {
    input.setCustomValidity(t("common.invalid"));
    input.reportValidity();
  }));
  return pick(label, input);
}

export function fieldLabel(text, id) { return el(`<label class="mono dim"${id ? ` for="${id}"` : ""}></label>`, text); }

// A range input with its ends marked, the chosen value and a Set button, under
// its label. format turns a number into the text shown for it.
export function sliderRow(label, { id, min, max, step = 1, value, format }, onSet) {
  const input = el(`<input type="range" min="${min}" max="${max}" step="${step}">`), shown = el(`<b></b>`);
  if (id) input.id = id; else input.setAttribute("aria-label", label);
  input.value = value;
  const show = () => { shown.textContent = format(+input.value); };
  show();
  input.addEventListener("input", show);
  const ends = el(`<span class="ends mono dim"></span>`, el(`<span></span>`, format(min)), el(`<span></span>`, format(max)));
  const box = document.createDocumentFragment();
  box.append(fieldLabel(label, id), el(`<div class="limit-row"></div>`, el(`<span class="slider"></span>`, input, ends), shown, chip(t("common.set"), () => onSet(+input.value), "primary")));
  return box;
}

// One choice out of a few, side by side. options are pairs of value and name.
// The pressed one moves only once onPick resolves to true.
export function segments(options, value, onPick, label) {
  const box = el(`<span class="seg"></span>`);
  if (label) {
    box.setAttribute("role", "group");
    box.setAttribute("aria-label", label);
  }
  for (const [v, name] of options) {
    const b = el(`<button></button>`, name);
    b.setAttribute("aria-pressed", v === value);
    b.addEventListener("click", async () => {
      if (await onPick(v, name) === true) for (const o of box.children) o.setAttribute("aria-pressed", o === b);
    });
    box.append(b);
  }
  return box;
}

// A dialog for what is looked at now and then: a title and what goes under
// it. One is open at a time.
const sheet = document.getElementById("sheet");
document.getElementById("sheet-close").addEventListener("click", () => sheet.close());
sheet.addEventListener("click", (e) => { if (e.target === sheet) sheet.close(); });
export function openSheet(title, ...nodes) {
  document.getElementById("sheet-title").textContent = title;
  document.getElementById("sheet-body").replaceChildren(...nodes);
  if (!sheet.open) sheet.showModal();
}
export function closeSheet() { sheet.close(); }
// A button across from a tab's title, for what belongs to the whole tab.
export function tabAction(label, onClick, kind) {
  const b = chip(label, onClick, kind);
  document.getElementById("tab-actions").append(b);
  return b;
}
