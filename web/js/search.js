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

function showResults(mine, found, failed, drives, loading) {
  const box = $("results"), out = [];
  const section = (label, entries) => { if (entries.length) out.push(el(`<span class="mono dim"></span>`, label), ...entries); };
  const place = (it, detail) => result(it.name, detail, () => {
    $("q").value = it.name;
    drop.setLngLat([it.lon, it.lat]).addTo(map);
    openPlace({ name: it.saved ? it.name : "", address: it.saved ? "" : [it.name, it.detail].filter(Boolean).join(", "), lat: it.lat, lon: it.lon, saved: !!it.saved, category: it.category, phone: it.phone, website: it.website });
  });
  section(t("search.places"), mine.map((p) => place(p, p.detail)));
  section(t("search.drives"), drives.map((d) => result(title(d.from) + " → " + title(d.to), dots(weekday(d.start) + " " + time(d.start), miles(d.meters), d.label), () => { closeResults(); showDrive(d); })));
  // How far each result is from the middle of the map, and a plain word
  // when none is near: the map data is OpenStreetMap, which lacks some
  // businesses, and a far-off namesake is otherwise all that shows.
  const c = map.getCenter(), middle = { lat: c.lat, lon: c.lng }, near = 80000;
  // Distances are from the car; "near here" is about the map in view.
  const car = state.now && state.now.lat ? state.now : middle;
  if (found.length && found.every((h) => apart(middle, h) > near)) out.push(empty(t("search.far")));
  section(t("search.addresses"), found.map((h) => place(h, dots(h.detail, miles(apart(car, h))))));
  // Until the search answers, empty rows hold its place.
  if (loading) out.push(...[0, 1, 2].map(() => el(`<div class="result skeleton" aria-hidden="true"><b></b><span></span></div>`)));
  else if (!out.length) out.push(empty(failed ? t("search.unavailable") : t("search.nothing")));
  box.setAttribute("aria-busy", !!loading);
  box.replaceChildren(...out);
  box.hidden = false;
  $("q").setAttribute("aria-expanded", "true");
}

let typing = 0;
$("q").addEventListener("input", (e) => {
  clearTimeout(typing);
  const q = e.target.value.trim();
  if (q.length < 2) return closeResults();
  typing = setTimeout(async () => {
    const mine = state.places.filter((p) => p.name.toLowerCase().includes(q.toLowerCase())).map((p) => ({ ...p, detail: t("search.savedPlace"), saved: true }));
    let failed = false;
    const c = map.getCenter();
    // A list already open keeps its rows while the next answer comes.
    if ($("results").hidden) showResults(mine, [], false, [], true);
    const [found, drives] = await Promise.all([
      getJSON("api/search?" + new URLSearchParams({ q, lat: c.lat, lon: c.lng, view: viewBox() })).catch(() => { failed = true; return []; }),
      // Drives whose label, start or end matches, newest first.
      getJSON("api/drives?" + new URLSearchParams({ q, brief: 1 })).then((r) => r.reverse().slice(0, 6)).catch(() => []),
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
