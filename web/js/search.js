import { $, choose, getJSON, page, startOfDay, state } from "./core.js";
import { apart, title } from "./drives.js";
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
// How far a result is from the car, or from the middle of the map while the
// car's position is not known.
export function away(spot) { return miles(apart(state.now && state.now.lat ? state.now : middle(), spot)); }

export function savedMatching(q) { return state.places.filter((p) => p.name.toLowerCase().includes(q.toLowerCase())); }
export function findAddresses(q) {
  const { lat, lon } = middle();
  return getJSON("api/search?" + new URLSearchParams({ q, lat, lon, view: viewBox() }));
}
// The rows of a result list: saved places, what belongs between, and the
// addresses found. row draws one place.
export function resultRows(mine, found, row, { between = [], failed, loading, far = t("search.far"), none = t("search.nothing") }) {
  const out = [...section(t("search.places"), mine.map(row)), ...between], c = middle(), near = 80000;
  // A plain word when no result is near the middle of the map: the map data
  // is OpenStreetMap, which lacks some businesses, and a far-off namesake is
  // otherwise all that shows.
  if (found.length && found.every((h) => apart(c, h) > near)) out.push(empty(far));
  out.push(...section(t("search.addresses"), found.map(row)));
  // Until the search answers, empty rows hold its place.
  if (loading) out.push(...[0, 1, 2].map(() => el(`<div class="result skeleton" aria-hidden="true"><b></b><span></span></div>`)));
  else if (!out.length) out.push(empty(failed ? t("search.unavailable") : none));
  return out;
}

function showResults(mine, found, failed, drives, loading) {
  const box = $("results");
  const place = (it) => result(it.name, it.saved ? it.detail : dots(it.detail, away(it)), () => {
    $("q").value = it.name;
    drop.setLngLat([it.lon, it.lat]).addTo(map);
    openPlace({ name: it.saved ? it.name : "", address: it.saved ? "" : [it.name, it.detail].filter(Boolean).join(", "), lat: it.lat, lon: it.lon, saved: !!it.saved, category: it.category, phone: it.phone, website: it.website });
  });
  const between = section(t("search.drives"), drives.map((d) => result(title(d.from) + " → " + title(d.to), dots(weekday(d.start) + " " + time(d.start), miles(d.meters), d.label), () => { closeResults(); showDrive(d); })));
  box.setAttribute("aria-busy", !!loading);
  box.replaceChildren(...resultRows(mine, found, place, { between, failed, loading }));
  box.hidden = false;
  $("q").setAttribute("aria-expanded", "true");
}

let typing = 0;
$("q").addEventListener("input", (e) => {
  clearTimeout(typing);
  const q = e.target.value.trim();
  if (q.length < 2) return closeResults();
  typing = setTimeout(async () => {
    const mine = savedMatching(q).map((p) => ({ ...p, detail: t("search.savedPlace"), saved: true }));
    let failed = false;
    // A list already open keeps its rows while the next answer comes.
    if ($("results").hidden) showResults(mine, [], false, [], true);
    const [found, drives] = await Promise.all([
      findAddresses(q).catch(() => { failed = true; return []; }),
      // Drives whose label, start or end matches, newest first.
      getJSON("api/drives?" + new URLSearchParams({ q, brief: 1, limit: 6 })).then((r) => r.reverse()).catch(() => []),
    ]);
    if ($("q").value.trim() === q) showResults(mine, found, failed, drives);
  }, 250);
});
$("q").addEventListener("keydown", (e) => {
  if (e.key === "Escape") closeResults();
  if (e.key === "Enter") $("results").querySelector(".result")?.click();
});
document.addEventListener("click", (e) => { if (!e.target.closest(".search-wrap")) closeResults(); });
// An open result list follows the map: zooming out or moving widens or
// shifts what counts as in view.
map.on("moveend", () => { if (!$("results").hidden && $("q").value.trim().length >= 2) $("q").dispatchEvent(new Event("input")); });
