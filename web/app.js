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
  const kind = (k) => ["==", ["get", "kind"], k];
  map.addLayer({ id: "route-glow", type: "line", source: "route", filter: ["!=", ["get", "kind"], "estimated"], layout: line, paint: { "line-color": ["case", kind("self"), "#5ff2e0", "#4da3ff"], "line-opacity": 0.18, "line-width": 16 } });
  // A dashed line says "roughly this way": the car did not report these points.
  map.addLayer({ id: "route-estimated", type: "line", source: "route", filter: kind("estimated"), layout: { "line-join": "round" }, paint: { "line-color": "#4da3ff", "line-opacity": 0.75, "line-width": 3, "line-dasharray": [1.5, 2] } });
  map.addLayer({ id: "route", type: "line", source: "route", filter: ["!=", ["get", "kind"], "estimated"], layout: line, paint: { "line-color": ["case", kind("self"), "#5ff2e0", "#4da3ff"], "line-width": 4 } });
  // The road the car plans to take from where it is now.
  map.addSource("ahead", { type: "geojson", data: empty });
  map.addLayer({ id: "ahead", type: "line", source: "ahead", layout: { "line-join": "round" }, paint: { "line-color": "#e6f0fb", "line-opacity": 0.55, "line-width": 2.5, "line-dasharray": [0.5, 2] } });
  map.addLayer({ id: "done", type: "line", source: "done", layout: line, paint: { "line-color": "#e6f0fb", "line-width": 4 } });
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
const drop = new maplibregl.Marker({
  anchor: "bottom",
  element: el(`<svg class="drop" viewBox="0 0 22 30" aria-hidden="true"><path d="M11 29 C11 29 21 17 21 11 A10 10 0 0 0 1 11 C1 17 11 29 11 29 Z" fill="#e6f0fb" stroke="#041020"/><circle cx="11" cy="11" r="4" fill="#2a6ff0"/></svg>`),
});
// Where the car is headed, shown while it drives with navigation on.
const flag = new maplibregl.Marker({
  anchor: "bottom-left",
  element: el(`<svg class="flag" viewBox="0 0 22 28" aria-hidden="true"><path d="M2 27 V2" stroke="#e6f0fb" stroke-width="2.5" stroke-linecap="round"/><path d="M3 3 H19 L15 8.5 L19 14 H3 Z" fill="#5ff2e0" stroke="#041020"/></svg>`),
});
let pins = [];

// --- state ----------------------------------------------------------------

const state = {
  range: "recent",
  anchor: startOfDay(new Date()),
  tab: "activity",
  drives: [],     // every drive in the shown range, oldest first
  charges: [],    // charging sessions in the shown range
  car: null,      // the car's latest readings
  plan: [],       // the planned trip's stops, in order
  chargers: false, // whether chargers are drawn on the map
  playing: false,
  playSet: [],    // the drives the player runs over
  sel: null,      // the selected drive, when one is picked from the feed
  place: null,    // the place shown in the place view
  now: null,      // where the car is
  // Playback runs over driving time only: parked hours between drives are
  // skipped. pos is seconds of driving since the start of the play set.
  pos: 0,
  total: 0,
  speed: 1,
  follow: true,
};
// One pass through any selection takes this long at 1×, whether it is a
// single errand or a month.
const PLAY_SECONDS = 30;
const SPEEDS = [1, 2, 4, 0.5];
const RECENT_DAYS = 14;
const NEAR_METERS = 150;

function startOfDay(d) { return new Date(d.getFullYear(), d.getMonth(), d.getDate()); }
function addDays(d, n) { return new Date(d.getFullYear(), d.getMonth(), d.getDate() + n); }

function bounds() {
  const a = state.anchor;
  if (state.range === "recent") return [addDays(startOfDay(new Date()), -RECENT_DAYS + 1), addDays(startOfDay(new Date()), 1)];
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
  const [from, to] = bounds();
  if (state.range === "month") return fmtMonth.format(from);
  if (state.range === "day") return fmtDay.format(from);
  return fmtShort.format(from) + " – " + fmtShort.format(addDays(to, -1));
}
function dayLabel(d) {
  const today = startOfDay(new Date()), day = startOfDay(d);
  if (+day === +today) return "Today";
  if (+day === +addDays(today, -1)) return "Yesterday";
  return fmtDayShort.format(d);
}

function miles(m) { const v = m / 1609.344; return (v < 10 ? v.toFixed(1) : Math.round(v)) + " mi"; }
function duration(s) {
  const m = Math.max(1, Math.round(s / 60));
  if (m < 60) return m + " min";
  if (m < 1440) return Math.floor(m / 60) + " h " + (m % 60) + " min";
  return Math.floor(m / 1440) + " d " + Math.floor((m % 1440) / 60) + " h";
}
function seconds(d) { return (new Date(d.end) - new Date(d.start)) / 1000; }
function coords(e) { return e.lat.toFixed(4) + ", " + e.lon.toFixed(4); }
// What to call a spot: the user's name for it, else its street address
// without the city, else its coordinates.
function title(e) { return e.name || (e.address ? e.address.split(", ")[0] : "") || coords(e); }
function apart(a, b) {
  const rad = Math.PI / 180, dLat = (b.lat - a.lat) * rad, dLon = (b.lon - a.lon) * rad;
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(a.lat * rad) * Math.cos(b.lat * rad) * Math.sin(dLon / 2) ** 2;
  return 12742000 * Math.asin(Math.sqrt(h));
}
function estimated(d) { return d.track.some((p) => p[3] & 1); }
// The share the car drove itself, over drives it actually reported: an
// estimated route says nothing about who was driving.
function selfShare(drives) {
  const known = drives.filter((d) => !estimated(d));
  const m = known.reduce((s, d) => s + d.meters, 0);
  return m ? { share: Math.round((known.reduce((s, d) => s + d.selfDrivenMeters, 0) / m) * 100), meters: known.reduce((s, d) => s + d.selfDrivenMeters, 0) } : { share: 0, meters: 0 };
}

async function getJSON(url, options) {
  const res = await fetch(url, options);
  if (!res.ok) throw new Error(res.status);
  return res.status === 204 ? null : res.json();
}

// --- the car, now ---------------------------------------------------------

async function refreshNow() {
  let now;
  try { now = await getJSON("api/now"); } catch (err) { return; }
  if (state.tab === "plan" && !$("feed-view").hidden) getJSON("api/plan").then((p) => {
    if (JSON.stringify(p) !== JSON.stringify(state.plan) && state.tab === "plan") { state.plan = p; drawPlan(); }
  }).catch(() => {});
  const moved = !state.now || state.now.at !== now.at;
  const first = !state.now;
  state.now = now;
  if (!now.at) {
    $("now-title").textContent = "No position yet";
    $("now-sub").textContent = "Waiting for the car to report";
    return;
  }
  const since = now.since ? new Date(now.since) : null;
  $("now-dot").className = "dot " + (now.driving ? "driving" : "parked");
  $("now-title").textContent = now.driving ? (now.heading ? "Driving to " + now.heading : "Driving") : "Parked at " + title(now);
  const left = now.driving && now.minutes != null ? " · " + (now.miles != null ? miles(now.miles * 1609.344) + ", " : "") + duration(now.minutes * 60) + " to go" : "";
  $("now-sub").textContent = since ? "since " + (startOfDay(since) < startOfDay(new Date()) ? fmtShort.format(since) + " " : "") + fmtTime.format(since) + (left || " · " + duration((Date.now() - since) / 1000)) : "";
  const extra = now.driving ? [now.arrive != null ? "Arrive with " + Math.round(now.arrive) + "%" : "", now.delay >= 1 ? Math.round(now.delay) + " min traffic delay" : ""].filter(Boolean).join(" · ") : "";
  $("now-extra").hidden = !extra;
  $("now-extra").textContent = extra;
  if (!$("player").hidden) return;
  placeCar();
  if (first) showNow(0);
  // A moving car adds to today's drive, so the feed is refreshed with it.
  if (moved && !first && now.driving && (state.range === "recent" || +state.anchor === +startOfDay(new Date()))) load(true);
}
function placeCar() {
  const now = state.now;
  if (!now || !now.at) return;
  // A moving car points the way it last travelled.
  const track = now.driving && state.drives.length ? state.drives[state.drives.length - 1].track : [];
  const [a, b] = track.slice(-2);
  const heading = b ? Math.atan2((b[2] - a[2]) * Math.cos(b[1] * Math.PI / 180), b[1] - a[1]) * 180 / Math.PI : 0;
  car.setLngLat([now.lon, now.lat]).setRotation(heading).addTo(map);
  if (now.dest) flag.setLngLat([now.dest.lon, now.dest.lat]).addTo(map); else flag.remove();
  map.getSource("ahead")?.setData(now.route ? { type: "Feature", geometry: { type: "LineString", coordinates: now.route.map(([lat, lon]) => [lon, lat]) } } : empty);
}
// Frames the car, together with its destination while it is driving to one.
function showNow(ms) {
  const now = state.now;
  if (now.dest) map.fitBounds(new maplibregl.LngLatBounds().extend([now.lon, now.lat]).extend([now.dest.lon, now.dest.lat]), { padding: padding(), maxZoom: 15, duration: ms });
  else map.easeTo({ center: [now.lon, now.lat], zoom: ms ? 15 : 12, duration: ms });
}
$("now").addEventListener("click", () => {
  if (!state.now || !state.now.at) return;
  closePlayer();
  showNow(reducedMotion ? 0 : 900);
});

// --- loading the feed -----------------------------------------------------

let request = 0;
async function load(quiet) {
  const mine = ++request;
  const [from, to] = bounds();
  $("datelabel").textContent = rangeLabel();
  $("datenav").hidden = state.range === "recent" || state.range === "custom";
  $("custom").hidden = state.range !== "custom";
  let drives, sessions;
  const range = new URLSearchParams({ from: from.toISOString(), to: to.toISOString() });
  try {
    // The charging log is extra: the drives still show if it fails.
    [drives, sessions] = await Promise.all([getJSON("api/drives?" + range), getJSON("api/charges?" + range).catch(() => [])]);
  } catch (err) {
    if (mine === request && !quiet) {
      $("count").textContent = "Could not load";
      $("totals").textContent = "Check the connection and try again";
      $("list").replaceChildren();
    }
    return;
  }
  // A slower, older request must not overwrite a newer one.
  if (mine !== request) return;
  state.drives = drives;
  state.charges = sessions;
  await ready;
  render();
  if (!quiet) {
    state.sel = null;
    closePlayer();
    drawRoutes(drives);
    placeCar();
    if (state.range !== "recent") fit(drives);
  } else if ($("player").hidden) { drawRoutes(drives); placeCar(); }
}

function render() {
  $("feed-view").dataset.tab = state.tab;
  $("play-all").hidden = true;
  $("list").replaceChildren();
  $("self-line").hidden = true;
  ({ activity: renderFeed, charging: renderCharges, totals: renderTotals, car: renderCar, plan: renderPlan })[state.tab]();
}
document.querySelectorAll(".tabs [data-tab]").forEach((b) => b.addEventListener("click", () => {
  state.tab = b.dataset.tab;
  document.querySelectorAll(".tabs [data-tab]").forEach((o) => o.setAttribute("aria-pressed", o === b));
  render();
}));

function stat(label, value, note, wide) {
  const node = el(`<div class="stat${wide ? " wide" : ""}"><span class="mono dim"></span><b></b><span class="dim"></span></div>`);
  node.children[0].textContent = label;
  node.children[1].textContent = value;
  node.children[2].textContent = note || "";
  return node;
}
const whole = new Intl.NumberFormat(undefined, { maximumFractionDigits: 0 });
function kwh(v) { return (v < 10 ? v.toFixed(1) : whole.format(v)) + " kWh"; }
function fahrenheit(c) { return Math.round(c * 9 / 5 + 32) + "°F"; }
// Energy per mile over the drives whose energy use is known.
function efficiency(drives) {
  const known = drives.filter((d) => d.energyUsed && d.meters > 800);
  const m = known.reduce((s, d) => s + d.meters, 0);
  return m ? Math.round(known.reduce((s, d) => s + d.energyUsed, 0) * 1000 / (m / 1609.344)) + " Wh/mi" : "";
}

// --- the trip plan --------------------------------------------------------

const ICONS = {
  up: '<path d="M3 10 L8 5 L13 10"/>',
  down: '<path d="M3 6 L8 11 L13 6"/>',
  remove: '<path d="M3 3 L13 13 M13 3 L3 13"/>',
};
function iconButton(kind, label) {
  const b = el(`<button class="icon"><svg aria-hidden="true" width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round">${ICONS[kind]}</svg></button>`);
  b.setAttribute("aria-label", label);
  return b;
}

async function savePlan(stops) {
  state.plan = await getJSON("api/plan", { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify(stops) });
  if (state.tab === "plan") drawPlan();
}

async function renderPlan() {
  $("count").textContent = "Trip plan";
  $("totals").textContent = "Loading";
  try { state.plan = await getJSON("api/plan"); } catch (err) { $("totals").textContent = "Could not load"; return; }
  if (state.tab === "plan") drawPlan();
}

function drawPlan(message, bad) {
  const p = state.plan, list = $("list");
  const left = p.filter((s) => !s.arrivedAt), current = left[0];
  $("totals").textContent = !p.length ? "No stops yet" : !left.length ? "Trip finished" : left.length + (left.length === 1 ? " stop to go" : " stops to go");
  list.replaceChildren();
  const actions = el(`<div class="plan-actions"><button class="chip primary"></button><button class="chip" aria-pressed="false">Chargers</button><button class="chip">Clear</button></div>`);
  const [send, chargers, clear] = actions.children;
  send.textContent = !current ? "Start trip" : current.sentAt ? "Send again" : p.some((s) => s.sentAt) ? "Send next stop" : "Start trip";
  send.disabled = !current;
  clear.disabled = !p.length;
  chargers.setAttribute("aria-pressed", state.chargers);
  chargers.title = "Show Tesla chargers on the map";
  send.addEventListener("click", async () => {
    send.disabled = true;
    drawStatus("Sending to the car");
    try {
      const res = await fetch("api/plan/send", { method: "POST" });
      if (!res.ok) throw new Error((await res.text()).trim() || res.status);
      state.plan = await res.json();
      drawPlan("Sent. Each next stop goes to the car when it parks at the one before.");
    } catch (err) {
      drawPlan(String(err.message || err).slice(0, 120), true);
    }
  });
  chargers.addEventListener("click", () => { state.chargers = !state.chargers; chargers.setAttribute("aria-pressed", state.chargers); loadChargers(); });
  clear.addEventListener("click", () => savePlan([]).catch(() => drawPlan("Could not save", true)));
  const status = el(`<p class="mono dim" id="plan-status" role="status"></p>`);
  status.textContent = message || "";
  if (bad) status.className = "mono bad";
  list.append(actions, status);

  p.forEach((s, i) => {
    const row = el(`<div class="plan-stop${s.arrivedAt ? " reached" : ""}"><span class="n">${i + 1}</span><span class="stop-main"><span class="stop-name"></span><span class="mono dim"></span></span></div>`);
    row.querySelector(".stop-name").textContent = s.name;
    row.querySelector(".mono").textContent = s.arrivedAt ? "Reached " + fmtTime.format(new Date(s.arrivedAt)) : s.sentAt ? "On the car's screen since " + fmtTime.format(new Date(s.sentAt)) : s === current ? "Next" : "Waiting";
    const move = (to) => { const next = [...p]; next.splice(to, 0, ...next.splice(i, 1)); savePlan(next).catch(() => drawPlan("Could not save", true)); };
    const up = iconButton("up", "Move " + s.name + " earlier"), down = iconButton("down", "Move " + s.name + " later"), remove = iconButton("remove", "Remove " + s.name);
    up.disabled = i === 0;
    down.disabled = i === p.length - 1;
    up.addEventListener("click", () => move(i - 1));
    down.addEventListener("click", () => move(i + 1));
    remove.addEventListener("click", () => savePlan(p.filter((o) => o !== s)).catch(() => drawPlan("Could not save", true)));
    row.querySelector(".stop-main").addEventListener("click", () => map.flyTo({ center: [s.lon, s.lat], zoom: Math.max(map.getZoom(), 13), duration: reducedMotion ? 0 : 900 }));
    row.append(up, down, remove);
    list.append(row);
  });
  if (!p.length) list.append(el(`<p class="empty">Search a place or drop a pin, then choose Add to trip. The first stop goes to the car when you start; each next one is sent when the car parks at the stop before it.</p>`));
}
function drawStatus(text) { const s = $("plan-status"); if (s) { s.className = "mono dim"; s.textContent = text; } }

// Tesla chargers in view, from the map data kept at home: where they are,
// not whether a stall is free.
let chargerPins = [], chargerRequest = 0;
async function loadChargers() {
  const mine = ++chargerRequest;
  let found = [];
  // Zoomed far out there are more than is useful to draw.
  if (state.chargers && map.getZoom() >= 6.5) {
    const b = map.getBounds();
    try { found = await getJSON("api/chargers?bbox=" + [b.getWest(), b.getSouth(), b.getEast(), b.getNorth()].map((v) => v.toFixed(4)).join(",")); } catch (err) { found = []; }
  }
  if (mine !== chargerRequest) return;
  chargerPins.forEach((m) => m.remove());
  chargerPins = found.map((c) => {
    const pin = el(`<button class="charger"><svg aria-hidden="true" width="12" height="12" viewBox="0 0 12 12" fill="currentColor"><path d="M7 0 L2 7 H5.5 L4.5 12 L10 5 H6.5 Z"/></svg></button>`);
    pin.setAttribute("aria-label", c.name + ", " + c.detail);
    pin.addEventListener("click", (ev) => { ev.stopPropagation(); openPlace({ name: "", address: [c.name, c.detail].filter(Boolean).join(", "), lat: c.lat, lon: c.lon, saved: false }); });
    return new maplibregl.Marker({ element: pin }).setLngLat([c.lon, c.lat]).addTo(map);
  });
}
map.on("moveend", () => { if (state.chargers) loadChargers(); });

function renderCharges() {
  const c = state.charges, list = $("list");
  $("count").textContent = c.length ? c.length + (c.length === 1 ? " charge" : " charges") : "No charging";
  $("totals").textContent = c.length ? kwh(c.reduce((s, x) => s + x.added, 0)) + " added" : "Nothing recorded in this range";
  let lastDay = "";
  for (const x of [...c].reverse()) {
    const start = new Date(x.start), end = x.end ? new Date(x.end) : null;
    if (dayLabel(start) !== lastDay) list.append(el(`<div class="day mono dim">${(lastDay = dayLabel(start))}</div>`));
    const row = el(`<button class="stop"><span class="marker"><i></i></span><span class="stop-main"><span class="stop-name"></span><span class="mono dim"></span><span class="mono dim"></span></span></button>`);
    const lines = row.querySelectorAll(".stop-main span");
    lines[0].textContent = x.place.lat ? title(x.place) : "Unknown place";
    lines[1].textContent = fmtTime.format(start) + (end ? " – " + fmtTime.format(end) + " · " + duration((end - start) / 1000) : " · charging now");
    lines[2].textContent = ["+" + kwh(x.added), x.batteryStart != null && x.batteryEnd != null ? Math.round(x.batteryStart) + "% → " + Math.round(x.batteryEnd) + "%" : "", x.power ? (x.fast ? "fast · " : "") + Math.round(x.power) + " kW" : ""].filter(Boolean).join(" · ");
    if (x.place.lat) row.addEventListener("click", () => openPlace(x.place));
    list.append(row);
  }
  if (!c.length) list.append(el(`<p class="empty">Charging sessions appear here from the car's next charge on.</p>`));
}

function renderTotals() {
  const d = state.drives, c = state.charges, list = $("list");
  const total = d.reduce((s, x) => s + x.meters, 0), self = selfShare(d);
  const used = d.reduce((s, x) => s + (x.energyUsed || 0), 0);
  $("count").textContent = "Totals";
  $("totals").textContent = state.range === "recent" ? "Last " + RECENT_DAYS + " days" : rangeLabel();
  const grid = el(`<div class="stats"></div>`);
  grid.append(
    stat("Distance", miles(total), (tripsOf(d).grouped ? tripsOf(d).trips.length + (tripsOf(d).trips.length === 1 ? " trip · " : " trips · ") : "") + d.length + (d.length === 1 ? " drive" : " drives")),
    stat("Driving time", d.length ? duration(d.reduce((s, x) => s + seconds(x), 0)) : "0 min"),
    stat("Self-driven", self.share + "%", self.meters ? miles(self.meters) + " of recorded driving" : ""),
    stat("Energy used", used ? kwh(used) : "No data", efficiency(d)),
    stat("Charged", c.length ? kwh(c.reduce((s, x) => s + x.added, 0)) : "0 kWh", c.length + (c.length === 1 ? " session" : " sessions")),
  );
  list.append(grid);

  // Arrivals grouped by spot, most visited first.
  const spots = [];
  for (const x of d) {
    const spot = spots.find((o) => apart(o.end, x.to) <= NEAR_METERS);
    if (spot) spot.n++; else spots.push({ end: x.to, n: 1 });
  }
  if (spots.length) list.append(el(`<div class="section mono dim">Most visited</div>`));
  for (const spot of spots.sort((a, b) => b.n - a.n).slice(0, 5)) {
    const row = el(`<button class="stop"><span class="marker"><i></i></span><span class="stop-main"><span class="stop-name"></span><span class="mono dim"></span></span></button>`);
    row.querySelector(".stop-name").textContent = title(spot.end);
    row.querySelector(".mono").textContent = spot.n + (spot.n === 1 ? " visit" : " visits");
    row.addEventListener("click", () => openPlace(spot.end));
    list.append(row);
  }

  const byLabel = new Map();
  for (const x of d) if (x.label) byLabel.set(x.label, { meters: (byLabel.get(x.label)?.meters || 0) + x.meters, n: (byLabel.get(x.label)?.n || 0) + 1 });
  if (byLabel.size) {
    const labels = el(`<div class="stats"></div>`);
    for (const [label, v] of byLabel) labels.append(stat(label, miles(v.meters), v.n + (v.n === 1 ? " drive" : " drives")));
    list.append(el(`<div class="section mono dim">By label</div>`), labels);
  }
  const [from, to] = bounds();
  const file = el(`<a class="chip export" download="drives.csv">Export these drives</a>`);
  file.href = "api/export?" + new URLSearchParams({ from: from.toISOString(), to: to.toISOString() });
  if (state.range === "day") return list.append(file);
  const perDay = new Map();
  for (const x of d) {
    const key = +startOfDay(new Date(x.start)), day = perDay.get(key) || { meters: 0, n: 0 };
    perDay.set(key, { meters: day.meters + x.meters, n: day.n + 1 });
  }
  const most = Math.max(1, ...[...perDay.values()].map((v) => v.meters));
  const cal = el(`<div class="cal"></div>`);
  for (const letter of "SMTWTFS") cal.append(el(`<span class="mono dim" aria-hidden="true">${letter}</span>`));
  for (let i = 0; i < from.getDay(); i++) cal.append(el(`<span></span>`));
  for (let day = from; day < to; day = addDays(day, 1)) {
    const v = perDay.get(+day), cell = el(`<button><i></i><b>${day.getDate()}</b></button>`), when = day;
    cell.firstChild.style.opacity = v ? 0.15 + 0.6 * (v.meters / most) : 0;
    cell.setAttribute("aria-label", fmtShort.format(day) + ": " + (v ? miles(v.meters) + ", " + v.n + (v.n === 1 ? " drive" : " drives") : "no drives"));
    cell.title = cell.getAttribute("aria-label");
    cell.addEventListener("click", () => {
      state.anchor = when;
      state.tab = "activity";
      document.querySelectorAll(".tabs [data-tab]").forEach((o) => o.setAttribute("aria-pressed", o.dataset.tab === "activity"));
      document.querySelector('[data-range="day"]').click();
    });
    cal.append(cell);
  }
  list.append(el(`<div class="section mono dim">By day</div>`), cal, file);
}

async function renderCar() {
  const list = $("list");
  $("count").textContent = "Car";
  $("totals").textContent = "Loading";
  let car;
  try { car = await getJSON("api/car"); } catch (err) { $("totals").textContent = "Could not load"; return; }
  if (state.tab !== "car") return;
  const r = {};
  for (const [k, v] of Object.entries(car.readings)) r[k] = v;
  const num = (k) => (typeof r[k] === "number" ? r[k] : null);
  const at = car.at ? new Date(car.at) : null;
  $("totals").textContent = at ? "As of " + dayLabel(at) + " " + fmtTime.format(at) : "No readings yet";
  const grid = el(`<div class="stats"></div>`);
  const show = (label, value, note, wide) => grid.append(stat(label, value ?? "No data", note, wide));
  show("Battery", num("BatteryLevel") != null ? Math.round(num("BatteryLevel")) + "%" : null, num("ChargeLimitSoc") != null ? "charges to " + Math.round(num("ChargeLimitSoc")) + "%" : "");
  show("Range", num("RatedRange") != null ? Math.round(num("RatedRange")) + " mi" : null);
  show("Odometer", num("Odometer") != null ? whole.format(num("Odometer")) + " mi" : null);
  show("Parked drain", car.drainPerDay != null ? car.drainPerDay.toFixed(1) + "% a day" : "Not yet known", car.drainPerDay != null ? "last 7 days" : "needs 6 parked hours");
  show("Cabin", num("InsideTemp") != null ? fahrenheit(num("InsideTemp")) : null);
  show("Outside", num("OutsideTemp") != null ? fahrenheit(num("OutsideTemp")) : null);
  // The car reports tire pressure in bar.
  const psi = (k) => (num(k) != null ? Math.round(num(k) * 14.5038) + " psi" : "No data");
  const tires = el(`<div class="stat wide"><span class="mono dim">Tires</span><div class="tires"></div><span class="dim"></span></div>`);
  if (num("TpmsRecommendedFront") != null) tires.lastChild.textContent = "Recommended " + psi("TpmsRecommendedFront") + " front, " + psi("TpmsRecommendedRear") + " rear";
  for (const [label, k] of [["Front left", "Fl"], ["Front right", "Fr"], ["Rear left", "Rl"], ["Rear right", "Rr"]]) {
    const cell = el(`<span><span class="dim"></span><span></span></span>`);
    cell.children[0].textContent = label;
    cell.children[1].textContent = psi("TpmsPressure" + k);
    tires.children[1].append(cell);
  }
  grid.append(tires);
  show("Software", typeof r.Version === "string" && r.Version ? r.Version : null, "", true);
  list.replaceChildren(grid);
}

// Home is the saved place of that name. Trips are counted from it.
function isHome(end) { return (end.name || "").trim().toLowerCase() === "home"; }

// A trip runs from Home to Home: it starts with the drive that leaves Home
// and ends with the drive that returns. Without a place called Home there
// is nothing to count from, and the drives come back as one run.
function tripsOf(d) {
  const grouped = d.some((x) => isHome(x.from) || isHome(x.to));
  const trips = [];
  for (const x of d) {
    const open = trips[trips.length - 1];
    if (grouped && open && !isHome(open[open.length - 1].to)) open.push(x); else if (grouped || !open) trips.push([x]); else open.push(x);
  }
  return { grouped, trips };
}

function renderFeed() {
  const d = state.drives;
  const total = d.reduce((s, x) => s + x.meters, 0), self = selfShare(d);
  $("count").textContent = d.length ? d.length + (d.length === 1 ? " drive" : " drives") : "No drives";
  $("totals").textContent = d.length
    ? miles(total) + " · " + duration(d.reduce((s, x) => s + seconds(x), 0))
    : state.range === "recent" ? "Nothing in the last " + RECENT_DAYS + " days" : "Nothing recorded in this range";
  $("self-line").hidden = !self.share;
  $("self-line").textContent = self.share + "% self-driven";
  $("play-all").hidden = !d.length;

  const list = $("list");
  list.replaceChildren();
  if (!d.length) return list.append(el(`<p class="empty">Drives appear here a few seconds after the car parks.</p>`));

  const { grouped, trips } = tripsOf(d);
  if (grouped) $("count").textContent = trips.length + (trips.length === 1 ? " trip · " : " trips · ") + $("count").textContent;
  const newest = d[d.length - 1];
  trips.reverse().forEach((drives, n) => {
    const first = drives[0], last = drives[drives.length - 1];
    // A drive still under way has not brought the car home yet, even when
    // home is where it is headed.
    const closed = isHome(last.to) && !(last === newest && state.now && state.now.driving);
    let into = list;
    if (grouped) {
      const stopCount = drives.filter((x) => !isHome(x.to)).length;
      into = el(`<div class="trip"><div class="trip-head"><span class="stop-main"><b></b><span class="mono dim"></span></span><button class="chip">Play</button></div></div>`);
      into.querySelector("b").textContent = "Trip · " + stopCount + (stopCount === 1 ? " stop" : " stops");
      into.querySelector(".mono").textContent = miles(drives.reduce((s, x) => s + x.meters, 0)) + " · " + duration(drives.reduce((s, x) => s + seconds(x), 0));
      if (!closed && last === newest) into.querySelector(".mono").append(el(`<span class="live"> · in progress</span>`));
      into.querySelector(".chip").setAttribute("aria-label", "Play this trip");
      into.querySelector(".chip").addEventListener("click", () => { state.sel = null; markLegs(); openPlayer(drives); play(); });
      // Between two trips the car sat at home.
      const later = trips[n - 1];
      if (later && closed && isHome(later[0].from)) list.append(el(`<div class="between mono dim">At home ${duration((new Date(later[0].start) - new Date(last.end)) / 1000)}</div>`));
      list.append(into);
    }
    let lastDay = "";
    const stop = (end, when, at, here) => {
      const day = dayLabel(at);
      if (day !== lastDay) into.append(el(`<div class="day mono dim">${day}</div>`));
      lastDay = day;
      const row = el(`<button class="stop${here ? " here" : ""}"><span class="marker"><i></i></span><span class="stop-main"><span class="stop-name"></span><span class="mono dim"></span></span></button>`);
      row.querySelector(".stop-name").textContent = title(end);
      row.querySelector(".mono").textContent = when;
      row.addEventListener("click", () => openPlace(end));
      into.append(row);
    };
    for (let i = drives.length - 1; i >= 0; i--) {
      const x = drives[i], after = drives[i + 1], arrive = new Date(x.end);
      const here = x === newest && state.now && !state.now.driving;
      if (x === newest && state.now && state.now.driving) stop(x.to, "On the way now", arrive);
      else if (after) stop(x.to, fmtTime.format(arrive) + " – " + fmtTime.format(new Date(after.start)) + " · " + duration((new Date(after.start) - arrive) / 1000), arrive);
      else stop(x.to, "Arrived " + fmtTime.format(arrive) + (here ? " · here now" : ""), arrive, here);

      const leg = el(`<button class="leg"><span class="marker"><i></i></span><span class="leg-main"><span class="mono"></span></span></button>`);
      const share = x.meters ? Math.round((x.selfDrivenMeters / x.meters) * 100) : 0;
      leg.querySelector(".mono").textContent = "Drove " + miles(x.meters) + " · " + duration(seconds(x));
      // Everything else about the drive goes on a second line, so the first
      // never wraps.
      const more = [estimated(x) ? "partly estimated" : "", x.label].filter(Boolean).join(" · ");
      if (share > 0 || more) {
        const second = el(`<span class="mono"></span>`);
        if (share > 0) second.append(el(`<span class="self">${share}% self-driven</span>`));
        second.append((share > 0 && more ? " · " : "") + more);
        leg.querySelector(".leg-main").append(second);
      }
      leg.setAttribute("aria-label", "Show the drive to " + title(x.to));
      leg.addEventListener("click", () => selectDrive(x, leg));
      leg.drive = x;
      into.append(leg);
    }
    stop(first.from, "Left " + fmtTime.format(new Date(first.start)), new Date(first.start));
  });
}

// --- the map --------------------------------------------------------------

// A drive's track split into runs of one kind, so each can be drawn its
// own way. Flags describe the stretch that ends at a point.
function features(drives) {
  const out = [];
  for (const d of drives) {
    let run = null;
    for (let i = 1; i < d.track.length; i++) {
      const p = d.track[i], q = d.track[i - 1];
      const kind = p[3] & 1 ? "estimated" : p[3] & 2 ? "self" : "manual";
      if (!run || run.properties.kind !== kind) {
        run = { type: "Feature", properties: { kind }, geometry: { type: "LineString", coordinates: [[q[2], q[1]]] } };
        out.push(run);
      }
      run.geometry.coordinates.push([p[2], p[1]]);
    }
  }
  return out;
}

function drawRoutes(drives) {
  map.getSource("route").setData({ type: "FeatureCollection", features: features(drives) });
  map.getSource("done").setData(empty);
  pins.forEach((p) => p.remove());
  const seen = [];
  pins = [];
  for (const d of drives) for (const e of [d.from, d.to]) {
    // One marker per spot, however many drives start or end there.
    if (seen.some((o) => apart(o, e) <= NEAR_METERS)) continue;
    seen.push(e);
    const pin = el(`<button class="pin"></button>`);
    pin.setAttribute("aria-label", title(e));
    pin.addEventListener("click", (ev) => { ev.stopPropagation(); openPlace(e); });
    pins.push(new maplibregl.Marker({ element: pin }).setLngLat([e.lon, e.lat]).addTo(map));
  }
}

function padding() {
  const side = $("side").getBoundingClientRect(), header = document.querySelector("header").getBoundingClientRect();
  const player = $("player").hidden ? null : $("player").getBoundingClientRect();
  if (phone.matches) return { top: header.bottom + 30, bottom: innerHeight - (player ? player.top : side.top) + 30, left: 40, right: 40 };
  return { top: header.bottom + 50, bottom: (player ? innerHeight - player.top : 0) + 50, left: side.right + 50, right: 60 };
}

function fit(drives) {
  if (!drives.length) return;
  const box = new maplibregl.LngLatBounds();
  for (const d of drives) for (const p of d.track) box.extend([p[2], p[1]]);
  map.fitBounds(box, { padding: padding(), maxZoom: 15, duration: reducedMotion ? 0 : 900 });
}

function markLegs() {
  document.querySelectorAll(".leg").forEach((leg) => leg.setAttribute("aria-current", leg.drive === state.sel));
}

function selectDrive(d) {
  state.sel = d;
  markLegs();
  openPlayer([d]);
}

// --- the place view -------------------------------------------------------

async function openPlace(spot) {
  closePlayer();
  closeResults();
  state.place = { ...spot };
  $("feed-view").hidden = true;
  $("place-view").hidden = false;
  $("name-form").hidden = true;
  $("send-status").textContent = "";
  $("send-status").className = "mono dim";
  $("side").setAttribute("data-open", "");
  renderPlace();
  ring.setLngLat([spot.lon, spot.lat]).addTo(map);
  map.flyTo({ center: [spot.lon, spot.lat], zoom: Math.max(map.getZoom(), 14), padding: padding(), duration: reducedMotion ? 0 : 900 });
  $("visits").replaceChildren(el(`<p class="empty">Loading visits</p>`));
  const at = new URLSearchParams({ lat: spot.lat, lon: spot.lon });
  // What the feed calls a spot may be the car's navigation name; only the
  // server knows whether the spot is a saved place and whether it alerts.
  getJSON("api/reverse?" + at).then((e) => {
    if (state.place.lat !== spot.lat || state.place.lon !== spot.lon) return;
    state.place.name = e.name || state.place.name || "";
    state.place.address = state.place.address || e.address;
    state.place.saved = !!e.name;
    state.place.alert = e.alert;
    renderPlace();
  }).catch(() => {});
  try {
    const visits = await getJSON("api/visits?" + at);
    if (state.place.lat === spot.lat && state.place.lon === spot.lon) renderVisits(visits);
  } catch (err) {
    $("visits").replaceChildren(el(`<p class="empty">Could not load visits.</p>`));
  }
}

function renderPlace() {
  const p = state.place;
  $("place-name").textContent = title(p);
  $("place-address").textContent = p.address && title(p) !== p.address ? p.address : p.detail || "";
  $("name-place").textContent = p.saved ? "Rename" : "Name this place";
  // Alerts hang on a saved place, so an unnamed spot has to be named first.
  $("alert").hidden = !p.saved;
  $("alert").setAttribute("aria-pressed", !!p.alert);
  $("alert").textContent = p.alert ? "Alerts on" : "Alerts off";
  $("alert").title = "Notify me when the car arrives here or leaves";
}

function renderVisits(visits) {
  $("visits-title").textContent = visits.length ? visits.length + (visits.length === 1 ? " visit" : " visits") : "Visits";
  if (!visits.length) return $("visits").replaceChildren(el(`<p class="empty">The car has not been here since recording began.</p>`));
  $("visits").replaceChildren(...visits.map((v) => {
    const a = v.arrive ? new Date(v.arrive) : null, l = v.leave ? new Date(v.leave) : null;
    const row = el(`<div class="visit"><b></b><span></span></div>`);
    const day = dayLabel(a || l);
    row.querySelector("b").textContent = day + " · " + (a && l ? fmtTime.format(a) + " – " + fmtTime.format(l) + " · " + duration((l - a) / 1000) : a ? "arrived " + fmtTime.format(a) + ", still here" : "left " + fmtTime.format(l));
    row.querySelector("span").textContent = [v.from ? "from " + title(v.from) : "", v.to ? "then to " + title(v.to) : ""].filter(Boolean).join(" · ");
    return row;
  }));
}

function closePlace() {
  state.place = null;
  ring.remove();
  drop.remove();
  $("place-view").hidden = true;
  $("feed-view").hidden = false;
}
$("back").addEventListener("click", closePlace);

$("name-place").addEventListener("click", () => {
  $("name-form").hidden = false;
  $("place-input").value = state.place.name || "";
  $("place-input").focus();
  $("place-input").select();
});
$("name-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  const name = $("place-input").value.trim();
  if (!name) return;
  try {
    await getJSON("api/places", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ name, lat: state.place.lat, lon: state.place.lon, alert: !!state.place.alert }) });
  } catch (err) {
    $("place-input").setCustomValidity("Could not save");
    return $("place-input").reportValidity();
  }
  state.place.name = name;
  state.place.saved = true;
  getJSON("api/places").then((p) => { places = p; }).catch(() => {});
  $("name-form").hidden = true;
  renderPlace();
  load(true);
  refreshNow();
});

$("add-stop").addEventListener("click", async () => {
  const p = state.place, status = $("send-status");
  try {
    const plan = await getJSON("api/plan");
    await savePlan([...plan, { name: title(p), address: /^\d/.test(p.address || "") ? p.address : "", lat: p.lat, lon: p.lon }]);
    status.className = "mono dim";
    status.textContent = "Added as stop " + state.plan.length + " of the trip";
  } catch (err) {
    status.className = "mono bad";
    status.textContent = "Could not add it to the trip";
  }
});

$("alert").addEventListener("click", async () => {
  const p = state.place;
  try {
    await getJSON("api/places", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ name: p.name, lat: p.lat, lon: p.lon, alert: !p.alert }) });
  } catch (err) {
    $("send-status").className = "mono bad";
    $("send-status").textContent = "Could not change alerts";
    return;
  }
  p.alert = !p.alert;
  renderPlace();
});

$("send").addEventListener("click", async () => {
  const p = state.place, status = $("send-status");
  $("send").disabled = true;
  status.className = "mono dim";
  status.textContent = "Sending to the car";
  try {
    const res = await fetch("api/send", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ lat: p.lat, lon: p.lon, address: /^\d/.test(p.address || "") ? p.address : "" }) });
    if (!res.ok) throw new Error((await res.text()).trim() || res.status);
    status.textContent = "Sent. It will show on the car's screen.";
  } catch (err) {
    status.className = "mono bad";
    status.textContent = String(err.message || err).slice(0, 120);
  }
  $("send").disabled = false;
});

// --- dropping a pin -------------------------------------------------------

function dropPin(lngLat) {
  drop.setLngLat(lngLat).addTo(map);
  openPlace({ name: "", address: "", lat: lngLat.lat, lon: lngLat.lng, saved: false });
}
map.on("contextmenu", (e) => { e.preventDefault(); dropPin(e.lngLat); });
// A long press is the touch version of a right click; iOS does not send
// the context menu event for it.
let press = 0;
map.on("touchstart", (e) => {
  clearTimeout(press);
  if (e.points.length === 1) press = setTimeout(() => dropPin(e.lngLat), 550);
});
for (const ev of ["touchend", "touchcancel", "touchmove", "move"]) map.on(ev, () => clearTimeout(press));

// --- search ---------------------------------------------------------------

let typing = 0, places = [];
getJSON("api/places").then((p) => { places = p; }).catch(() => {});
function closeResults() {
  $("results").hidden = true;
  $("q").setAttribute("aria-expanded", "false");
}
function showResults(mine, found, failed) {
  const box = $("results");
  box.replaceChildren();
  const add = (label, items) => {
    if (!items.length) return;
    box.append(el(`<span class="mono dim">${label}</span>`));
    for (const it of items) {
      const b = el(`<button class="result" role="option"><b></b><span></span></button>`);
      b.querySelector("b").textContent = it.name;
      b.querySelector("span").textContent = it.detail || "";
      b.addEventListener("click", () => {
        $("q").value = it.name;
        drop.setLngLat([it.lon, it.lat]).addTo(map);
        openPlace({ name: it.saved ? it.name : "", address: it.saved ? "" : [it.name, it.detail].filter(Boolean).join(", "), lat: it.lat, lon: it.lon, saved: !!it.saved });
      });
      box.append(b);
    }
  };
  add("Your places", mine);
  add("Addresses", found);
  if (!mine.length && !found.length) box.append(el(`<p class="empty">${failed ? "Address search is not available right now." : "Nothing found."}</p>`));
  box.hidden = false;
  $("q").setAttribute("aria-expanded", "true");
}
$("q").addEventListener("input", (e) => {
  clearTimeout(typing);
  const q = e.target.value.trim();
  if (q.length < 2) return closeResults();
  typing = setTimeout(async () => {
    const mine = places.filter((p) => p.name.toLowerCase().includes(q.toLowerCase())).map((p) => ({ ...p, detail: "Saved place", saved: true }));
    let found = [], failed = false;
    const c = map.getCenter();
    try { found = await getJSON("api/search?" + new URLSearchParams({ q, lat: c.lat, lon: c.lng })); } catch (err) { failed = true; }
    if ($("q").value.trim() === q) showResults(mine, found, failed);
  }, 250);
});
$("q").addEventListener("keydown", (e) => {
  if (e.key === "Escape") closeResults();
  if (e.key === "Enter") $("results").querySelector(".result")?.click();
});
document.addEventListener("click", (e) => { if (!e.target.closest(".search-wrap")) closeResults(); });

// --- playback -------------------------------------------------------------

// path is every point of the play set in order, with the driving time at
// which playback reaches it.
let path = [];
function index() {
  path = [];
  let offset = 0;
  state.playSet.forEach((d, i) => {
    const t0 = d.track[0][0];
    for (const [t, lat, lon] of d.track) path.push({ at: offset + (t - t0), clock: t, lat, lon, drive: i });
    offset += d.track[d.track.length - 1][0] - t0;
    d.endAt = offset;
  });
  state.total = offset;
}

function openPlayer(drives) {
  if (state.place) closePlace();
  flag.remove();
  map.getSource("ahead")?.setData(empty);
  pause();
  state.playSet = drives;
  index();
  $("player").hidden = false;
  document.body.classList.add("playing-open");
  drawRoutes(drives);
  showDriveStats(drives.length === 1 ? drives[0] : null);
  $("ticks").replaceChildren(...drives.map((d) => {
    const s = document.createElement("span");
    s.style.left = (state.total ? (d.endAt / state.total) * 100 : 0) + "%";
    return s;
  }));
  fit(drives);
  seek(0);
}

// The figures for one drive, shown under the timeline.
function showDriveStats(d) {
  const box = $("drive-stats");
  box.hidden = $("label-form").hidden = !d;
  if (!d) return;
  $("label").value = d.label || "";
  $("label-status").textContent = "";
  $("labels").replaceChildren(...[...new Set(state.drives.map((x) => x.label).filter(Boolean))].map((l) => Object.assign(document.createElement("option"), { value: l })));
  const mi = d.meters / 1609.344, hours = seconds(d) / 3600;
  const items = [
    ["Distance", miles(d.meters)],
    ["Time", duration(seconds(d))],
    ["Average", hours ? Math.round(mi / hours) + " mph" : ""],
    ["Top speed", d.maxSpeed != null ? Math.round(d.maxSpeed) + " mph" : ""],
    ["Energy", d.energyUsed ? kwh(d.energyUsed) : ""],
    ["Efficiency", efficiency([d])],
    ["Battery", d.batteryStart != null && d.batteryEnd != null ? Math.round(d.batteryStart) + "% → " + Math.round(d.batteryEnd) + "%" : ""],
    ["Outside", d.outsideTemp != null ? fahrenheit(d.outsideTemp) : ""],
    ["Self-driven", d.selfDrivenMeters ? Math.round((d.selfDrivenMeters / d.meters) * 100) + "%" : ""],
  ].filter(([, v]) => v);
  box.replaceChildren(...items.map(([label, value]) => {
    const item = el(`<span><span class="mono dim"></span><span></span></span>`);
    item.children[0].textContent = label;
    item.children[1].textContent = value;
    return item;
  }));
}

$("label-form").addEventListener("submit", (e) => { e.preventDefault(); $("label").blur(); });
$("label").addEventListener("change", async () => {
  const d = state.playSet[0], label = $("label").value.trim();
  try {
    const res = await fetch("api/labels", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ start: d.start, label }) });
    if (!res.ok) throw new Error(res.status);
  } catch (err) {
    $("label-status").textContent = "Could not save";
    return;
  }
  d.label = label;
  $("label-status").textContent = label ? "Saved" : "Removed";
  if (state.tab === "activity") { renderFeed(); markLegs(); }
});

function closePlayer() {
  if ($("player").hidden) return;
  pause();
  $("player").hidden = true;
  document.body.classList.remove("playing-open");
  state.sel = null;
  markLegs();
  drawRoutes(state.drives);
  placeCar();
}
$("close-player").addEventListener("click", closePlayer);
$("play-all").addEventListener("click", () => { state.sel = null; markLegs(); openPlayer(state.drives); play(); });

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
  [...$("ticks").children].forEach((t, i) => t.classList.toggle("done", state.playSet[i].endAt <= state.pos));
  if (!at) return;
  const d = state.playSet[at.drive];
  const when = new Date(at.clock * 1000);
  const arrived = state.pos >= d.endAt;
  $("now-time").textContent = dayLabel(when) + " · " + fmtTime.format(when);
  $("now-label").textContent = (arrived ? "Arrived · " : "Driving to · ") + title(d.to);
  $("scrub").setAttribute("aria-valuetext", $("now-time").textContent + ", " + $("now-label").textContent);

  if (at.bearing !== null) lastBearing = at.bearing;
  car.setLngLat([at.lon, at.lat]).setRotation(lastBearing).addTo(map);

  // The travelled part of the current drive is drawn brighter. Earlier
  // drives keep their own colours so a month of driving does not turn into
  // one white knot.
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
$("scrub").addEventListener("input", (e) => seek((e.target.value / 1000) * state.total));
$("speed").addEventListener("click", () => {
  state.speed = SPEEDS[(SPEEDS.indexOf(state.speed) + 1) % SPEEDS.length];
  $("speed").textContent = (state.speed === 0.5 ? "½" : state.speed) + "×";
  $("speed").setAttribute("aria-label", "Playback speed, " + state.speed + " times");
});
// Dragging the map during playback is the user taking the camera back.
map.on("dragstart", () => { state.follow = false; });

document.querySelectorAll("[data-range]").forEach((b) => b.addEventListener("click", () => {
  state.range = b.dataset.range;
  document.querySelectorAll("[data-range]").forEach((o) => o.setAttribute("aria-pressed", o === b));
  if (state.range === "custom" && !$("from").value) {
    const iso = (d) => d.getFullYear() + "-" + String(d.getMonth() + 1).padStart(2, "0") + "-" + String(d.getDate()).padStart(2, "0");
    $("from").value = iso(addDays(state.anchor, -6));
    $("to").value = iso(state.anchor);
  }
  load();
}));
function step(dir) {
  if (state.range === "recent" || state.range === "custom") return;
  const a = state.anchor;
  state.anchor = state.range === "month" ? new Date(a.getFullYear(), a.getMonth() + dir, 1) : addDays(a, dir * (state.range === "week" ? 7 : 1));
  load();
}
$("prev").addEventListener("click", () => step(-1));
$("next").addEventListener("click", () => step(1));
$("from").addEventListener("change", () => load());
$("to").addEventListener("change", () => load());

$("expand").addEventListener("click", () => {
  const open = $("side").toggleAttribute("data-open");
  $("expand").setAttribute("aria-expanded", open);
});

document.addEventListener("keydown", (e) => {
  if (e.target.closest("input, button, textarea")) return;
  if (e.key === " " && !$("player").hidden) { e.preventDefault(); state.playing ? pause() : play(); }
  if (e.key === "Escape") state.place ? closePlace() : closePlayer();
});

refreshNow().then(() => load());
// The car reports every 10 seconds while it moves.
setInterval(refreshNow, 10000);
