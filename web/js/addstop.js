import { $, getJSON, state } from "./core.js";
import { title } from "./drives.js";
import { t } from "./lang.js";
import { drop, map } from "./map.js";
import { streetAddress } from "./place.js";
import { away, findAddresses, resultRows, savedMatching } from "./search.js";
import { result, say } from "./ui.js";
import { dots } from "./units.js";

// The dialog that adds stops to the planned trip. add saves one stop and
// note reports to the Plan tab, for a stop picked once the dialog is closed.
const dialog = $("add-dialog"), input = $("add-q"), list = $("add-results"), status = $("add-status");
let add, note, names = [], added = new Set();

export function openAddStop(to) {
  ({ add, note } = to);
  names = [];
  added = new Set();
  input.value = "";
  say(status, "");
  show();
  dialog.showModal();
}
$("add-close").addEventListener("click", () => dialog.close());
$("add-done").addEventListener("click", () => dialog.close());
// Only the backdrop reports the dialog itself as what was clicked: its
// padding sits on the parts inside.
dialog.addEventListener("click", (e) => { if (e.target === dialog) dialog.close(); });
// The button that opened the dialog is drawn anew with every added stop, so
// the browser cannot give the focus back by itself.
dialog.addEventListener("close", () => { if (!state.picking) $("plan-add")?.focus(); });

function row(it) {
  const spot = it.lat + "," + it.lon;
  let busy = false;
  const b = result(it.name, dots(it.detail, away(it)), async (e) => {
    // A double click means one stop.
    if (busy || e.detail > 1) return;
    busy = true;
    try {
      await add({ name: it.name, address: streetAddress({ address: [it.name, it.detail].filter(Boolean).join(", ") }), lat: it.lat, lon: it.lon });
      names.push(it.name);
      added.add(spot);
      b.classList.add("added");
      say(status, t("plan.addedNow", { stops: names.join(", ") }));
    } catch (err) {
      say(status, t("plan.addFailed"), true);
    }
    busy = false;
  });
  b.classList.toggle("added", added.has(spot));
  return b;
}

async function show() {
  const q = input.value.trim(), mine = savedMatching(q);
  const fill = (found, how) => {
    list.replaceChildren(...resultRows(mine, found, row, { far: t("plan.far"), ...how }));
    list.setAttribute("aria-busy", !!how.loading);
    list.dataset.shows = how.loading ? "" : q;
  };
  if (q.length < 2) return fill([], { none: t("plan.addHint") });
  if (!list.dataset.shows) fill([], { loading: true });
  let failed = false;
  const found = await findAddresses(q).catch(() => { failed = true; return []; });
  if (input.value.trim() === q) fill(found, { failed });
}
let typing = 0;
input.addEventListener("input", () => {
  clearTimeout(typing);
  typing = setTimeout(show, 250);
});
input.addEventListener("keydown", (e) => {
  // Rows still showing the last search must not be added for this one.
  if (e.key !== "Enter" || !list.dataset.shows || list.dataset.shows !== input.value.trim()) return;
  list.querySelector(".result")?.click();
  input.select();
});

// --- picking a point on the map ---------------------------------------------

function picking(on) {
  state.picking = on;
  document.body.classList.toggle("picking", on);
  $("pick-hint").hidden = !on;
  map[on ? "on" : "off"]("click", picked);
  document[on ? "addEventListener" : "removeEventListener"]("keydown", escape, true);
}
export function stopPicking() { if (state.picking) picking(false); }
function cancel() {
  stopPicking();
  $("plan-add")?.focus();
}
function escape(e) {
  if (e.key !== "Escape") return;
  // Escape also closes the place view, which was not what was asked for.
  e.stopPropagation();
  cancel();
}
$("add-pick").addEventListener("click", () => {
  picking(true);
  dialog.close();
  $("pick-cancel").focus();
});
$("pick-cancel").addEventListener("click", cancel);

async function picked(e) {
  const { lat, lng: lon } = e.lngLat;
  cancel();
  drop.setLngLat(e.lngLat).addTo(map);
  // A point without a known address is still a stop, named by its position.
  const at = await getJSON("api/reverse?" + new URLSearchParams({ lat, lon })).catch(() => ({}));
  const spot = { name: at.name || "", address: at.address || "", lat, lon };
  try {
    await add({ name: title(spot), address: streetAddress(spot), lat, lon });
    note(t("plan.addedNow", { stops: title(spot) }));
  } catch (err) {
    note(t("plan.addFailed"), true);
  }
  drop.remove();
}
