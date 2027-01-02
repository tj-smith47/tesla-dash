import { $, choose, getJSON, page, startOfDay, state } from "./core.js";
import { driverOf, apart, title } from "./drives.js";
import { t } from "./lang.js";
import { drop, map, viewBox } from "./map.js";
import { closePlace, closeResults, openPlace } from "./place.js";
import { selectDrive } from "./playback.js";
import { el, empty, result } from "./ui.js";
import { dots, miles, time, weekday } from "./units.js";

// Jumps to a drive found by search: its day, with the drive selected.
async function showDrive(found) {
  state.anchor = startOfDay(new Date(found.start));
  choose("range", "day");
  choose("tab", "activity");
  if (state.place) closePlace();
  await page.load();
  const d = state.drives.find((x) => x.start === found.start);
  if (d) selectDrive(d);
}

const section = (label, rows) => (rows.length ? [el(`<span class="mono dim"></span>`, label), ...rows] : []);
const middle = () => { const c = map.getCenter(); return { lat: c.lat, lon: c.lng }; };
const car = () => (state.now && state.now.lat ? state.now : null);
// How far a result is from the car, or from the middle of the map while the
// car's position is not known.
export function away(spot) { return miles(apart(car() || middle(), spot)); }
// Where the closest result is counted from: the car, or the middle of the map
// once it has been moved to somewhere without the car. A map of a whole
// continent with no car on it says nothing about where.
function origin() {
  const c = car();
  if (c && (map.getZoom() < 6 || map.getBounds().contains([c.lon, c.lat]))) return { lat: c.lat, lon: c.lon };
  return map.getZoom() < 6 ? {} : middle();
}

export function savedMatching(q) { return state.places.filter((p) => p.name.toLowerCase().includes(q.toLowerCase())); }
export function findAddresses(q) {
  return getJSON("api/search?" + new URLSearchParams({ q, ...origin(), view: viewBox() }));
}
// Makes an input search as it is typed in. show(q) looks q up and returns the
// function that draws what it found in list. Enter picks the first row, which
// is the closest match, and waits for it when the search is still running.
export function searchBox(input, list, show, picked = () => {}) {
  let timer, turn = 0, shown = "", enter = false;
  const pick = () => {
    enter = false;
    turn++;
    list.querySelector(".result")?.click();
    picked();
  };
  const run = async () => {
    clearTimeout(timer);
    const mine = ++turn, q = input.value.trim(), draw = await show(q);
    // Typed on, picked or closed since.
    if (mine !== turn) return;
    draw();
    shown = q;
    if (enter) pick();
  };
  input.addEventListener("input", () => {
    clearTimeout(timer);
    turn++;
    shown = "";
    enter = false;
    if (input.value.trim().length < 2) run();
    else timer = setTimeout(run, 250);
  });
  input.addEventListener("keydown", (e) => {
    if (e.key !== "Enter" || e.isComposing || input.value.trim().length < 2) return;
    e.preventDefault();
    if (shown === input.value.trim()) return pick();
    enter = true;
    run();
  });
  return { run, stop: () => { clearTimeout(timer); turn++; enter = false; } };
}
// The rows of a result list: saved places, the addresses found, and what
// belongs after them. row draws one place.
export function resultRows(q, mine, found, row, { after = [], failed, loading, far = t("search.far"), none = t("search.nothing") }) {
  const out = section(t("search.places"), mine.map(row)), c = { ...middle(), ...origin() }, near = 160000;
  // A plain word when no result is nearby: the map data is OpenStreetMap,
  // which lacks some businesses, and a far-off namesake is otherwise all that
  // shows. A search that names the far-off city needs no such word.
  const last = q.toLowerCase().split(/[\s,]+/).pop();
  if (found.length && found.every((h) => apart(c, h) > near && !h.detail.toLowerCase().includes(last))) out.push(empty(far));
  out.push(...section(t("search.addresses"), found.map(row)), ...after);
  // Until the search answers, empty rows hold its place.
  if (loading) out.push(...[0, 1, 2].map(() => el(`<div class="result skeleton" aria-hidden="true"><b></b><span></span></div>`)));
  else if (!out.length) out.push(empty(failed ? t("search.unavailable") : none));
  return out;
}

function showResults(q, mine, found, failed, drives, loading) {
  const box = $("results");
  const place = (it) => result(it.name, it.saved ? it.detail : dots(it.detail, away(it)), () => {
    $("q").value = it.name;
    drop.setLngLat([it.lon, it.lat]).addTo(map);
    openPlace({ name: it.saved ? it.name : "", address: it.saved ? "" : [it.name, it.detail].filter(Boolean).join(", "), lat: it.lat, lon: it.lon, saved: !!it.saved, category: it.category, phone: it.phone, website: it.website });
  });
  const after = section(t("search.drives"), drives.map((d) => result(title(d.from) + " → " + title(d.to), dots(weekday(d.start) + " " + time(d.start), miles(d.meters), d.label, driverOf(d)), () => { closeResults(); showDrive(d); })));
  box.setAttribute("aria-busy", !!loading);
  box.replaceChildren(...resultRows(q, mine, found, place, { after, failed, loading }));
  box.hidden = false;
  $("q").setAttribute("aria-expanded", "true");
}

const main = searchBox($("q"), $("results"), async (q) => {
  if (q.length < 2) return () => closeResults(true);
  const mine = savedMatching(q).map((p) => ({ ...p, detail: t("search.savedPlace"), saved: true }));
  let failed = false;
  // A list already open keeps its rows while the next answer comes.
  if ($("results").hidden) showResults(q, mine, [], false, [], true);
  const [found, drives] = await Promise.all([
    findAddresses(q).catch(() => { failed = true; return []; }),
    // Drives whose label, driver, start or end matches, newest first.
    getJSON("api/drives?" + new URLSearchParams({ q, brief: 1, limit: 6 })).then((r) => r.reverse()).catch(() => []),
  ]);
  return () => showResults(q, mine, found, failed, drives);
});
const close = () => { main.stop(); closeResults(); };
$("q").addEventListener("keydown", (e) => { if (e.key === "Escape") close(); });
// On a phone the search fills the screen from the first tap until a result
// is picked or it is cancelled: the list has room and no panel lies over it.
$("q").addEventListener("focus", () => $("q").closest(".search-wrap").classList.add("searching"));
$("q-cancel").addEventListener("click", close);
document.addEventListener("click", (e) => { if (!e.target.closest(".search-wrap")) close(); });
// An open result list follows the map: moving it shifts what is closest.
map.on("moveend", () => { if (!$("results").hidden && $("q").value.trim().length >= 2) main.run(); });
