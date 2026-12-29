"use strict";

const $ = (id) => document.getElementById(id);
const reducedMotion = matchMedia("(prefers-reduced-motion: reduce)").matches;
const phone = matchMedia("(max-width: 760px)");

// --- map ------------------------------------------------------------------

const NAVY = "#070d18";
function flavor() {
  const f = { ...basemaps.namedFlavor("dark") };
  const road = { other: "#13223a", minor: "#13223a", link: "#1c3050", major: "#1c3050", highway: "#2a4670" };
  for (const key of Object.keys(f)) {
    if (typeof f[key] !== "string") continue;
    if (key.includes("halo") || key.includes("casing")) f[key] = NAVY;
    else if (key.includes("label")) f[key] = "#6584ad";
    else {
      const kind = Object.keys(road).find((k) => key.replace(/^(tunnel|bridges)_/, "").startsWith(k));
      if (kind) f[key] = road[kind];
    }
  }
  Object.assign(f, {
    background: NAVY, earth: NAVY, water: "#06182b", buildings: "#0b1626", pier: "#0b1626",
    park_a: "#0a1c22", park_b: "#0a1c22", wood_a: "#0a1c22", wood_b: "#0a1c22", scrub_a: "#0a1a22", scrub_b: "#0a1a22",
    zoo: "#0a1c22", glacier: "#0c1a2a", sand: "#0b1622", beach: "#0b1622",
    hospital: "#0b1524", industrial: "#0a1321", school: "#0b1524", pedestrian: "#0a1321",
    aerodrome: "#0b1524", runway: "#17263a", military: "#0a1321",
    railway: "#16263b", boundaries: "#22395a",
    city_label: "#8fa6c2", state_label: "#4a6488", country_label: "#6584ad", ocean_label: "#2f5c8f",
  });
  if (f.landcover) for (const k of Object.keys(f.landcover)) f.landcover[k] = k === "glacier" ? "#0c1a2a" : k === "forest" ? "#08151c" : NAVY;
  return f;
}

const map = new maplibregl.Map({
  container: "map",
  attributionControl: { compact: true },
  dragRotate: false,
  pitchWithRotate: false,
  center: [-98, 39],
  zoom: 3,
  maxZoom: 18,
  style: {
    version: 8,
    glyphs: location.origin + "/fonts/{fontstack}/{range}.pbf",
    sprite: location.origin + "/sprites/dark",
    sources: {
      protomaps: {
        type: "vector",
        tiles: [location.origin + "/tiles/{z}/{x}/{y}"],
        maxzoom: 15,
        attribution: '<a href="https://protomaps.com">Protomaps</a> © <a href="https://openstreetmap.org">OpenStreetMap</a>',
      },
    },
    // Shops and other points of interest are left out: the page is about the
    // car's own stops, and their icons would compete with the stop markers.
    layers: basemaps.layers("protomaps", flavor(), { lang: "en" }).filter((l) => !l.id.startsWith("pois")),
  },
});
map.touchZoomRotate.disableRotation();

const empty = { type: "FeatureCollection", features: [] };
const ready = new Promise((resolve) => map.on("load", () => {
  map.addSource("route", { type: "geojson", data: empty });
  map.addSource("done", { type: "geojson", data: empty });
  const line = { "line-cap": "round", "line-join": "round" };
  map.addLayer({ id: "route-glow", type: "line", source: "route", layout: line, paint: { "line-color": "#4da3ff", "line-opacity": 0.18, "line-width": 16 } });
  map.addLayer({ id: "route", type: "line", source: "route", layout: line, paint: { "line-color": "#4da3ff", "line-width": 4 } });
  map.addLayer({ id: "done", type: "line", source: "done", layout: line, paint: { "line-color": "#cfe6ff", "line-width": 4 } });
  resolve();
}));

function el(html) {
  const t = document.createElement("template");
  t.innerHTML = html.trim();
  return t.content.firstChild;
}

const car = new maplibregl.Marker({
  rotationAlignment: "map",
  element: el(`<svg class="car" viewBox="-11 -19 22 38" aria-hidden="true"><g transform="scale(1.15)"><rect x="-7" y="-14" width="14" height="28" rx="5" fill="#2a6ff0" stroke="#cfe3ff" stroke-width="1"/><rect x="-5" y="-7" width="10" height="11" rx="2" fill="#07101d"/><rect x="-5" y="10.5" width="10" height="1.5" fill="#e0342b"/></g></svg>`),
});
const ring = new maplibregl.Marker({
  element: el(`<svg class="ring" viewBox="0 0 80 80" fill="none" stroke="#4da3ff" aria-hidden="true"><circle cx="40" cy="40" r="20" stroke-width="1.5"/><circle class="spin" cx="40" cy="40" r="30" stroke-width="1" stroke-opacity="0.55" stroke-dasharray="2 6"/><path d="M40 2 V10 M40 70 V78 M2 40 H10 M70 40 H78" stroke-width="1.5"/></svg>`),
});
let pins = [];

// --- state ----------------------------------------------------------------

const state = {
  range: "day",
  anchor: startOfDay(new Date()),
  q: "",
  drives: [],
  sel: -1,
  // Playback runs over driving time only: parked hours between drives are
  // skipped. pos is seconds of driving since the start of the selection.
  pos: 0,
  total: 0,
  playing: false,
  speed: 1,
  follow: true,
};
// One pass through any selection takes this long at 1×, whether it is a
// single errand or a month.
const PLAY_SECONDS = 30;
const SPEEDS = [1, 2, 4, 0.5];

function startOfDay(d) { return new Date(d.getFullYear(), d.getMonth(), d.getDate()); }
function addDays(d, n) { return new Date(d.getFullYear(), d.getMonth(), d.getDate() + n); }

function bounds() {
  const a = state.anchor;
  if (state.range === "week") {
    const start = addDays(a, -a.getDay());
    return [start, addDays(start, 7)];
  }
  if (state.range === "month") return [new Date(a.getFullYear(), a.getMonth(), 1), new Date(a.getFullYear(), a.getMonth() + 1, 1)];
  if (state.range === "custom") {
    const from = $("from").valueAsDate, to = $("to").valueAsDate;
    // Date inputs give UTC midnights; the range is meant in local days.
    const local = (d) => new Date(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate());
    if (from && to && from <= to) return [local(from), addDays(local(to), 1)];
  }
  return [a, addDays(a, 1)];
}

const fmtDay = new Intl.DateTimeFormat(undefined, { weekday: "long", month: "long", day: "numeric" });
const fmtShort = new Intl.DateTimeFormat(undefined, { month: "short", day: "numeric" });
const fmtMonth = new Intl.DateTimeFormat(undefined, { month: "long", year: "numeric" });
const fmtTime = new Intl.DateTimeFormat(undefined, { hour: "numeric", minute: "2-digit" });
const fmtDayShort = new Intl.DateTimeFormat(undefined, { weekday: "short", month: "short", day: "numeric" });

function rangeLabel() {
  if (state.q) return "All time";
  const [from, to] = bounds();
  if (state.range === "month") return fmtMonth.format(from);
  if (state.range === "day") return (phone.matches ? fmtDayShort : fmtDay).format(from);
  return fmtShort.format(from) + " – " + fmtShort.format(addDays(to, -1));
}

function miles(m) { const v = m / 1609.344; return (v < 10 ? v.toFixed(1) : Math.round(v)) + " mi"; }
function duration(s) {
  const m = Math.max(1, Math.round(s / 60));
  return m < 60 ? m + " min" : Math.floor(m / 60) + " h " + (m % 60) + " min";
}
function seconds(d) { return (new Date(d.end) - new Date(d.start)) / 1000; }
function coords(e) { return e.lat.toFixed(4) + ", " + e.lon.toFixed(4); }

// --- loading --------------------------------------------------------------

let request = 0;
async function load() {
  const mine = ++request;
  const params = new URLSearchParams();
  if (state.q) params.set("q", state.q);
  else {
    const [from, to] = bounds();
    params.set("from", from.toISOString());
    params.set("to", to.toISOString());
  }
  $("datelabel").textContent = rangeLabel();
  $("datenav").classList.toggle("off", !!state.q || state.range === "custom");
  let drives;
  try {
    const res = await fetch("api/drives?" + params);
    if (!res.ok) throw new Error(res.status);
    drives = await res.json();
  } catch (err) {
    if (mine === request) showError();
    return;
  }
  // A slower, older request must not overwrite a newer one.
  if (mine !== request) return;
  state.drives = drives;
  state.sel = -1;
  pause();
  index();
  await ready;
  render();
  fit(state.drives);
  seek(0);
}

function showError() {
  $("count").textContent = "Could not load";
  $("totals").textContent = "Check the connection and try again";
  $("list").replaceChildren();
}

// path is every point of every drive in order, with the driving time at
// which playback reaches it.
let path = [];
function index() {
  path = [];
  let offset = 0;
  state.drives.forEach((d, i) => {
    d.offset = offset;
    for (const [t, lat, lon] of d.track) path.push({ at: offset + (t - d.track[0][0]), clock: t, lat, lon, drive: i });
    offset += d.track[d.track.length - 1][0] - d.track[0][0];
    d.endAt = offset;
  });
  state.total = offset;
}

// --- rendering ------------------------------------------------------------

function render() {
  const n = state.drives.length;
  const hasData = n > 0;
  $("count").textContent = hasData ? n + (n === 1 ? " destination" : " destinations") : "No drives";
  $("totals").textContent = hasData
    ? miles(state.drives.reduce((s, d) => s + d.meters, 0)) + " · " + duration(state.total)
    : state.q ? "Nothing matches that name" : "Nothing recorded in this range";
  for (const id of ["play", "speed", "scrub"]) $(id).disabled = !hasData;

  const list = $("list");
  list.replaceChildren();
  let lastDay = "";
  const multiDay = state.q || state.range !== "day";
  state.drives.forEach((d, i) => {
    const end = new Date(d.end);
    const day = fmtDayShort.format(end);
    if (multiDay && day !== lastDay) {
      list.append(el(`<div class="day mono dim">${day}</div>`));
      lastDay = day;
    }
    const row = el(`<div class="row"><button class="stop"><span class="badge">${i + 1}</span><span class="stop-main"><span class="stop-name"></span><span class="mono dim">${duration(seconds(d))} · ${miles(d.meters)}</span></span><span class="mono dim">${fmtTime.format(end)}</span></button><button class="rename" aria-label="Name this place"><svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M11 2.5 L13.5 5 L5.5 13 L2.5 13.5 L3 10.5 Z"/></svg></button></div>`);
    const name = row.querySelector(".stop-name");
    name.textContent = d.to.name || coords(d.to);
    name.classList.toggle("unnamed", !d.to.name);
    row.querySelector(".stop").addEventListener("click", () => select(i));
    row.querySelector(".rename").addEventListener("click", () => rename(row, d));
    list.append(row);
  });
  if (!hasData) list.append(el(`<p class="empty">Drives appear here a few seconds after the car parks.</p>`));

  map.getSource("route").setData({
    type: "FeatureCollection",
    features: state.drives.map((d) => ({ type: "Feature", geometry: { type: "LineString", coordinates: d.track.map(([, lat, lon]) => [lon, lat]) } })),
  });
  pins.forEach((p) => p.remove());
  pins = state.drives.map((d, i) => {
    const pin = el(`<button class="pin" aria-label="Destination ${i + 1}">${i + 1}</button>`);
    pin.addEventListener("click", (e) => { e.stopPropagation(); select(i); });
    return new maplibregl.Marker({ element: pin }).setLngLat([d.to.lon, d.to.lat]).addTo(map);
  });
  ring.remove();
  if (!hasData) car.remove();

  const ticks = $("ticks");
  ticks.replaceChildren(...state.drives.map((d) => {
    const s = document.createElement("span");
    s.style.left = (state.total ? (d.endAt / state.total) * 100 : 0) + "%";
    return s;
  }));
  markCurrent();
}

function markCurrent() {
  document.querySelectorAll(".row").forEach((row, i) => {
    const on = i === state.sel;
    row.toggleAttribute("data-current", on);
    row.querySelector(".stop").setAttribute("aria-current", on);
  });
}

function rename(row, d) {
  const form = el(`<form class="name-form"><label class="sr" for="place-name">Name for this place</label><input id="place-name" maxlength="80" placeholder="Name this place" autocomplete="off"><button>Save</button></form>`);
  const input = form.querySelector("input");
  input.value = d.to.name;
  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    const name = input.value.trim();
    if (!name) return;
    const res = await fetch("api/places", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ name, lat: d.to.lat, lon: d.to.lon }) });
    if (res.ok) load();
    else input.setCustomValidity("Could not save"), input.reportValidity();
  });
  input.addEventListener("keydown", (e) => { if (e.key === "Escape") form.replaceWith(row); });
  row.replaceWith(form);
  input.focus();
  input.select();
}

function padding() {
  const stops = $("stops").getBoundingClientRect(), player = $("player").getBoundingClientRect();
  const header = document.querySelector("header").getBoundingClientRect();
  if (phone.matches) return { top: header.bottom + 30, bottom: innerHeight - stops.top + 30, left: 40, right: 40 };
  return { top: header.bottom + 50, bottom: innerHeight - player.top + 50, left: stops.right + 50, right: 60 };
}

function fit(drives) {
  if (!drives.length) return;
  const box = new maplibregl.LngLatBounds();
  for (const d of drives) for (const [, lat, lon] of d.track) box.extend([lon, lat]);
  map.fitBounds(box, { padding: padding(), maxZoom: 15, duration: reducedMotion ? 0 : 900 });
}

function select(i) {
  state.sel = i;
  const d = state.drives[i];
  pause();
  seek(d.endAt);
  ring.setLngLat([d.to.lon, d.to.lat]).addTo(map);
  fit([d]);
  markCurrent();
  if (phone.matches) $("stops").removeAttribute("data-open"), $("summary").setAttribute("aria-expanded", "false");
}

// --- playback -------------------------------------------------------------

function locate(pos) {
  if (!path.length) return null;
  let lo = 0, hi = path.length - 1;
  while (lo < hi) {
    const mid = (lo + hi + 1) >> 1;
    if (path[mid].at <= pos) lo = mid; else hi = mid - 1;
  }
  const a = path[lo], b = path[Math.min(lo + 1, path.length - 1)];
  // Between two drives there is no road to interpolate along: the car is
  // parked at the end of one until the next begins.
  const f = b.drive === a.drive && b.at > a.at ? (pos - a.at) / (b.at - a.at) : 0;
  // The car points along the stretch it is on; at the last point of a drive
  // that is the stretch it just finished.
  let from = a, to = b;
  if (b === a || b.drive !== a.drive) { from = path[Math.max(lo - 1, 0)]; to = a; }
  return {
    i: lo,
    lat: a.lat + (b.lat - a.lat) * f,
    lon: a.lon + (b.lon - a.lon) * f,
    clock: a.clock + (b.clock - a.clock) * f,
    drive: a.drive,
    bearing: from === to || from.drive !== to.drive ? null : Math.atan2((to.lon - from.lon) * Math.cos(a.lat * Math.PI / 180), to.lat - from.lat) * 180 / Math.PI,
  };
}

let lastBearing = 0;
function seek(pos) {
  state.pos = Math.max(0, Math.min(pos, state.total));
  const at = locate(state.pos);
  const share = state.total ? state.pos / state.total : 0;
  $("fill").style.width = share * 100 + "%";
  $("scrub").value = Math.round(share * 1000);
  [...$("ticks").children].forEach((t, i) => t.classList.toggle("done", state.drives[i].endAt <= state.pos));
  if (!at) {
    $("now-time").innerHTML = "&nbsp;";
    $("now-label").innerHTML = "&nbsp;";
    $("scrub").removeAttribute("aria-valuetext");
    return;
  }
  const d = state.drives[at.drive];
  const when = new Date(at.clock * 1000);
  const multiDay = state.q || state.range !== "day";
  const arrived = state.pos >= d.endAt;
  $("now-time").textContent = (multiDay ? fmtShort.format(when) + " · " : "") + fmtTime.format(when);
  $("now-label").textContent = (arrived ? "Arrived · " : "Driving to · ") + (d.to.name || "stop " + (at.drive + 1));
  $("scrub").setAttribute("aria-valuetext", $("now-time").textContent + ", " + $("now-label").textContent);

  if (at.bearing !== null) lastBearing = at.bearing;
  car.setLngLat([at.lon, at.lat]).setRotation(lastBearing).addTo(map);

  // The travelled part of the current drive is drawn brighter. Earlier
  // drives stay in the route colour so a month of driving does not turn
  // into one white knot.
  const done = [];
  for (let k = at.i; k >= 0 && path[k].drive === at.drive; k--) done.unshift([path[k].lon, path[k].lat]);
  done.push([at.lon, at.lat]);
  map.getSource("done")?.setData(state.pos > 0 && done.length > 1 ? { type: "Feature", geometry: { type: "LineString", coordinates: done } } : empty);

  if (state.playing && state.follow) map.easeTo({ center: [at.lon, at.lat], duration: 0 });
}

let frame = 0, lastTick = 0;
function tick(now) {
  if (!state.playing) return;
  const dt = (now - lastTick) / 1000;
  lastTick = now;
  seek(state.pos + dt * (state.total / PLAY_SECONDS) * state.speed);
  if (state.pos >= state.total) return pause();
  frame = requestAnimationFrame(tick);
}

const PLAY_ICON = '<path d="M5 3 L15 9 L5 15 Z"/>';
const PAUSE_ICON = '<rect x="4" y="3" width="4" height="12" rx="1"/><rect x="10" y="3" width="4" height="12" rx="1"/>';

function play() {
  if (!state.total) return;
  if (state.pos >= state.total) seek(0);
  state.playing = true;
  state.follow = true;
  state.sel = -1;
  ring.remove();
  markCurrent();
  const at = locate(state.pos);
  // Close enough to read street names, without losing the shape of the trip.
  map.easeTo({ center: [at.lon, at.lat], zoom: Math.max(map.getZoom(), 13), duration: reducedMotion ? 0 : 600 });
  $("play-icon").innerHTML = PAUSE_ICON;
  $("play").setAttribute("aria-label", "Pause");
  lastTick = performance.now();
  // The camera move above must finish before following starts, or the two
  // fight over the centre.
  setTimeout(() => { lastTick = performance.now(); frame = requestAnimationFrame(tick); }, reducedMotion ? 0 : 620);
}

function pause() {
  state.playing = false;
  cancelAnimationFrame(frame);
  $("play-icon").innerHTML = PLAY_ICON;
  $("play").setAttribute("aria-label", "Play");
}

// --- controls -------------------------------------------------------------

$("play").addEventListener("click", () => (state.playing ? pause() : play()));
$("scrub").addEventListener("input", (e) => { state.sel = -1; ring.remove(); markCurrent(); seek((e.target.value / 1000) * state.total); });
$("speed").addEventListener("click", () => {
  state.speed = SPEEDS[(SPEEDS.indexOf(state.speed) + 1) % SPEEDS.length];
  const label = state.speed === 0.5 ? "½" : state.speed;
  $("speed").textContent = label + "×";
  $("speed").setAttribute("aria-label", "Playback speed, " + state.speed + " times");
});
// Dragging the map during playback is the user taking the camera back.
map.on("dragstart", () => { state.follow = false; });

document.querySelectorAll("[data-range]").forEach((b) => b.addEventListener("click", () => {
  state.range = b.dataset.range;
  document.querySelectorAll("[data-range]").forEach((o) => o.setAttribute("aria-pressed", o === b));
  $("custom").hidden = state.range !== "custom";
  if (state.range === "custom" && !$("from").value) {
    const iso = (d) => d.getFullYear() + "-" + String(d.getMonth() + 1).padStart(2, "0") + "-" + String(d.getDate()).padStart(2, "0");
    $("from").value = iso(addDays(state.anchor, -6));
    $("to").value = iso(state.anchor);
  }
  load();
}));
function step(dir) {
  if (state.q || state.range === "custom") return;
  const a = state.anchor;
  state.anchor = state.range === "month" ? new Date(a.getFullYear(), a.getMonth() + dir, 1) : addDays(a, dir * (state.range === "week" ? 7 : 1));
  load();
}
$("prev").addEventListener("click", () => step(-1));
$("next").addEventListener("click", () => step(1));
$("from").addEventListener("change", load);
$("to").addEventListener("change", load);

let typing = 0;
$("q").addEventListener("input", (e) => {
  clearTimeout(typing);
  typing = setTimeout(() => { state.q = e.target.value.trim(); load(); }, 250);
});

$("summary").addEventListener("click", () => {
  if (!phone.matches) return;
  const open = $("stops").toggleAttribute("data-open");
  $("summary").setAttribute("aria-expanded", open);
});
function layout() { $("summary").setAttribute("aria-expanded", !phone.matches || $("stops").hasAttribute("data-open")); }
phone.addEventListener("change", layout);
layout();

document.addEventListener("keydown", (e) => {
  if (e.target.closest("input, button, textarea")) return;
  if (e.key === " ") { e.preventDefault(); state.playing ? pause() : play(); }
  if (e.key === "ArrowLeft") step(-1);
  if (e.key === "ArrowRight") step(1);
});

// Open on the most recent day that has a drive, which is what someone
// checking the site usually wants, and is never an empty page.
(async () => {
  try {
    const span = await (await fetch("api/span")).json();
    if (span.last) state.anchor = startOfDay(new Date(span.last));
    if (span.lat !== undefined) map.jumpTo({ center: [span.lon, span.lat], zoom: 11 });
  } catch (err) { /* load() reports a failing connection */ }
  load();
})();
