"use strict";

// Every address the page uses is relative to where it was opened, so the
// same page works at the site's root and under a share link.
const BASE = new URL(".", location.href).href;
// A share link shows one fixed set of drives and nothing else.
const SHARED = location.pathname.startsWith("/s/");
document.body.classList.toggle("shared", SHARED);

const $ = (id) => document.getElementById(id);
const reducedMotion = matchMedia("(prefers-reduced-motion: reduce)").matches;
const phone = matchMedia("(max-width: 760px)");

// --- map ------------------------------------------------------------------

// --- themes ---------------------------------------------------------------

// A theme is ten colors. The page, the map and the lines drawn on it all
// take theirs from these, so adding a preset is adding one entry here.
//   bg     behind everything, and the map's land
//   panel  boxes over the map          row   raised rows inside a box
//   line   borders                     text, dim   words and quieter words
//   accent buttons, routes, focus      live  the car's own and live things
//   ink    words on an accent button   warn  cautions
const THEMES = {
  midnight: { name: "Midnight", bg: "#070d18", panel: "#0b1422", row: "#12233a", line: "#1d3350", text: "#e6f0fb", dim: "#8fa6c2", accent: "#4da3ff", live: "#5ff2e0", ink: "#041020", warn: "#ffb454" },
  graphite: { name: "Graphite", bg: "#0e0f11", panel: "#16181b", row: "#202327", line: "#30343a", text: "#eceef1", dim: "#9aa1ab", accent: "#d7dce3", live: "#7fe0c3", ink: "#0e0f11", warn: "#ffb454" },
  ember: { name: "Ember", bg: "#120b09", panel: "#1b110e", row: "#2a1a15", line: "#43291f", text: "#f7ebe4", dim: "#bd9d8d", accent: "#ff7a45", live: "#ffd166", ink: "#1a0a04", warn: "#ffd166" },
  forest: { name: "Forest", bg: "#08120d", panel: "#0d1a13", row: "#15291e", line: "#22412f", text: "#e6f5ec", dim: "#8fb39f", accent: "#4fd18b", live: "#b6f09c", ink: "#04140b", warn: "#ffb454" },
  daylight: { name: "Daylight", light: true, bg: "#eef2f6", panel: "#ffffff", row: "#f1f5f9", line: "#cfd8e3", text: "#0f1b2a", dim: "#536579", accent: "#1f6feb", live: "#0a9e8a", ink: "#ffffff", warn: "#a15c00" },
};
// The owner's own colors, kept on the device so the first paint has them.
const luminance = (hex) => [0, 1, 2].reduce((s, i) => s + parseInt(hex.slice(1 + i * 2, 3 + i * 2), 16) * [0.2126, 0.7152, 0.0722][i], 0) / 255;
try {
  const c = JSON.parse(localStorage.getItem("theme.custom") || "null");
  if (c && /^#[0-9a-f]{6}$/.test(c.bg || "")) THEMES.custom = { ...THEMES.midnight, ...c, name: "Custom", light: luminance(c.bg) > 0.5 };
} catch (err) { /* A damaged entry leaves the presets. */ }
// The device's own choice, else the site's default (THEME), else Midnight.
// THEME_ACCENT recolors the accent of whichever preset is in use.
const themeName = [localStorage.getItem("theme"), localStorage.getItem("theme.default")].find((n) => THEMES[n]) || "midnight";
const T = { ...THEMES[themeName] };
if (/^#[0-9a-f]{6}$/i.test(localStorage.getItem("theme.accent") || "")) T.accent = localStorage.getItem("theme.accent");
// A color part of the way from one to another.
function mix(from, to, part) {
  const ch = (hex, i) => parseInt(hex.slice(1 + i * 2, 3 + i * 2), 16);
  return "#" + [0, 1, 2].map((i) => Math.round(ch(from, i) + (ch(to, i) - ch(from, i)) * part).toString(16).padStart(2, "0")).join("");
}
// paint puts a theme's colors on the page. The map keeps the colors it was
// drawn with until the page loads again.
function paint(T) {
  const root = document.documentElement.style;
  for (const [name, value] of Object.entries({ bg: T.bg, panel: T.panel, row: T.row, line: T.line, "line-soft": mix(T.line, T.bg, 0.2), text: T.text, dim: T.dim, blue: T.accent, self: T.live, ink: T.ink, warn: T.warn, bad: T.light ? "#b3261e" : "#ff8f8f", ok: T.light ? "#1a7f43" : "#7dff9a" })) root.setProperty("--" + name, value);
  root.colorScheme = T.light ? "light" : "dark";
}
paint(T);

// The map's colors, worked out from the theme: land is the background, and
// water, parks, roads and names are steps from it toward the other colors.
function flavor() {
  const f = { ...basemaps.namedFlavor(T.light ? "light" : "dark") };
  const land = T.bg, green = mix(land, "#1f9a55", T.light ? 0.16 : 0.1), built = mix(land, T.text, 0.035);
  const road = { other: mix(land, T.line, 0.6), minor: mix(land, T.line, 0.6), link: T.line, major: T.line, highway: mix(T.line, T.dim, 0.3) };
  if (T.light) Object.assign(road, { other: T.panel, minor: T.panel, link: T.panel, major: T.panel, highway: mix(T.panel, T.warn, 0.25) });
  for (const key of Object.keys(f)) {
    if (typeof f[key] !== "string") continue;
    if (key.includes("halo")) f[key] = land;
    else if (key.includes("casing")) f[key] = T.light ? T.line : land;
    else if (key.includes("label")) f[key] = mix(T.dim, land, 0.3);
    else {
      const kind = Object.keys(road).find((k) => key.replace(/^(tunnel|bridges)_/, "").startsWith(k));
      if (kind) f[key] = road[kind];
    }
  }
  Object.assign(f, {
    background: land, earth: land, water: mix(land, T.accent, T.light ? 0.3 : 0.1), buildings: built, pier: built,
    park_a: green, park_b: green, wood_a: green, wood_b: green, scrub_a: green, scrub_b: green,
    zoo: green, glacier: mix(land, T.text, 0.06), sand: built, beach: built,
    hospital: built, industrial: mix(land, T.text, 0.02), school: built, pedestrian: mix(land, T.text, 0.02),
    aerodrome: built, runway: mix(land, T.line, 0.7), military: mix(land, T.text, 0.02),
    railway: mix(land, T.line, 0.7), boundaries: mix(T.line, T.dim, 0.15),
    city_label: T.dim, state_label: mix(T.dim, land, 0.5), country_label: mix(T.dim, land, 0.3), ocean_label: mix(land, T.accent, 0.5),
  });
  if (f.landcover) for (const k of Object.keys(f.landcover)) f.landcover[k] = k === "glacier" ? mix(land, T.text, 0.06) : k === "forest" ? mix(land, "#1f9a55", T.light ? 0.12 : 0.06) : land;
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
    glyphs: BASE + "fonts/{fontstack}/{range}.pbf",
    sprite: BASE + "sprites/dark",
    sources: {
      protomaps: {
        type: "vector",
        tiles: [BASE + "tiles/{z}/{x}/{y}"],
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
  map.addLayer({ id: "route-glow", type: "line", source: "route", filter: ["!=", ["get", "kind"], "estimated"], layout: line, paint: { "line-color": ["case", kind("self"), T.live, T.accent], "line-opacity": 0.18, "line-width": 16 } });
  // A dashed line says "roughly this way": the car did not report these points.
  map.addLayer({ id: "route-estimated", type: "line", source: "route", filter: kind("estimated"), layout: { "line-join": "round" }, paint: { "line-color": T.accent, "line-opacity": 0.75, "line-width": 3, "line-dasharray": [1.5, 2] } });
  map.addLayer({ id: "route", type: "line", source: "route", filter: ["!=", ["get", "kind"], "estimated"], layout: line, paint: { "line-color": ["case", kind("self"), T.live, T.accent], "line-width": 4 } });
  // The road the car plans to take from where it is now.
  map.addSource("ahead", { type: "geojson", data: empty });
  map.addLayer({ id: "ahead", type: "line", source: "ahead", layout: { "line-join": "round" }, paint: { "line-color": T.text, "line-opacity": 0.55, "line-width": 2.5, "line-dasharray": [0.5, 2] } });
  map.addLayer({ id: "done", type: "line", source: "done", layout: line, paint: { "line-color": T.text, "line-width": 4 } });
  resolve();
}));

function el(html) {
  const t = document.createElement("template");
  t.innerHTML = html.trim();
  return t.content.firstChild;
}

const car = new maplibregl.Marker({
  rotationAlignment: "map",
  element: el(`<svg class="car" viewBox="-12 -20 24 40" aria-hidden="true"></svg>`),
});
const ring = new maplibregl.Marker({
  element: el(`<svg class="ring" viewBox="0 0 80 80" fill="none" stroke="${T.accent}" aria-hidden="true"><circle cx="40" cy="40" r="20" stroke-width="1.5"/><circle class="spin" cx="40" cy="40" r="30" stroke-width="1" stroke-opacity="0.55" stroke-dasharray="2 6"/><path d="M40 2 V10 M40 70 V78 M2 40 H10 M70 40 H78" stroke-width="1.5"/></svg>`),
});
const drop = new maplibregl.Marker({
  anchor: "bottom",
  element: el(`<svg class="drop" viewBox="0 0 22 30" aria-hidden="true"><path d="M11 29 C11 29 21 17 21 11 A10 10 0 0 0 1 11 C1 17 11 29 11 29 Z" fill="${T.text}" stroke="${T.bg}"/><circle cx="11" cy="11" r="4" style="fill: var(--car, #2a6ff0)"/></svg>`),
});
// Where the car is headed, shown while it drives with navigation on.
const flag = new maplibregl.Marker({
  anchor: "bottom-left",
  element: el(`<svg class="flag" viewBox="0 0 22 28" aria-hidden="true"><path d="M2 27 V2" stroke="${T.text}" stroke-width="2.5" stroke-linecap="round"/><path d="M3 3 H19 L15 8.5 L19 14 H3 Z" fill="${T.live}" stroke="${T.bg}"/></svg>`),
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
  // Which overlays are drawn; the owner's choice is kept between visits.
  chargers: !SHARED && localStorage.getItem("layer.chargers") !== "off",
  vehicle: localStorage.getItem("layer.vehicle") !== "off",
  // Off until asked for: the map stays clean by default.
  businesses: !SHARED && localStorage.getItem("layer.businesses") === "on",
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

// Units and currency, from the site's settings. They are kept on the device
// between visits so the first paint is right, and a change loads the page
// again.
const U = { distance: "mi", temperature: "F", pressure: "psi", currency: "$" };
try { for (const [k, v] of Object.entries(JSON.parse(localStorage.getItem("prefs") || "{}"))) if (v) U[k] = v; } catch (err) { /* Defaults. */ }
const km = () => U.distance === "km";
// miles takes meters. far and fast take the car's own miles and miles an hour.
function miles(m) { const v = m / (km() ? 1000 : 1609.344); return (v < 10 ? v.toFixed(1) : Math.round(v)) + (km() ? " km" : " mi"); }
function far(mi) { return whole.format(km() ? mi * 1.609344 : mi) + (km() ? " km" : " mi"); }
function fast(mph) { return Math.round(km() ? mph * 1.609344 : mph) + (km() ? " km/h" : " mph"); }
// The car reports tire pressure in bar.
function pressure(bar) { return U.pressure === "bar" ? bar.toFixed(1) + " bar" : U.pressure === "kPa" ? Math.round(bar * 100) + " kPa" : Math.round(bar * 14.5038) + " psi"; }
function perDistance(kWh, meters) { return Math.round(kWh * 1000 / (meters / (km() ? 1000 : 1609.344))) + (km() ? " Wh/km" : " Wh/mi"); }
function money(v) { return U.currency + v.toFixed(2); }
function sitePrefs(p) {
  state.prefs = p;
  const units = JSON.stringify({ distance: p.distance, temperature: p.temperature, pressure: p.pressure, currency: p.currency });
  const custom = p.themeCustom || "";
  const changed = units !== (localStorage.getItem("prefs") || "{}") || custom !== (localStorage.getItem("theme.custom") || "");
  localStorage.setItem("prefs", units);
  localStorage.setItem("theme.custom", custom);
  if (changed && !$("settings").open) location.reload();
}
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

// With several cars on one site, every request names the one this device is
// looking at, by its number in the list the site gives.
const CAR = localStorage.getItem("car") || "";
function call(url, options = {}) {
  return fetch(url, CAR ? { ...options, headers: { ...(options.headers || {}), "X-Car": CAR } } : options);
}
async function getJSON(url, options) {
  const res = await call(url, options);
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
  if (now.car && now.car !== carName) { carName = now.car; rename(document.body); }
  identify(now.car, now.model, now.color);
  // Controls the login does not allow are left off the page.
  const can = now.can || {};
  for (const [name, ok] of Object.entries({ sender: can.sender, nav: can.nav, commands: can.commands, charging: can.charging })) document.body.classList.toggle("no-" + name, !ok);
  const prefs = now.prefs || {};
  sitePrefs(prefs);
  siteTheme(prefs.theme || now.theme, now.accent);
  state.can = now.can || {};
  // More than one car: a chooser beside the name. A change starts the page
  // again as the other car.
  const pick = $("car-pick");
  if ((now.cars || []).length > 1 && !pick.options.length) {
    now.cars.forEach((c, i) => pick.append(new Option(c.name || c.model || "Car " + (i + 1), i, false, String(i) === (CAR || "0"))));
    pick.hidden = false;
    pick.addEventListener("change", () => {
      localStorage.setItem("car", pick.value);
      for (const k of ["car.name", "car.model", "car.color"]) localStorage.removeItem(k);
      location.reload();
    });
  }
  // A new installation is walked through its settings once.
  if (!SHARED && !prefs.setup && !state.asked) { state.asked = true; openSettings(true); }
  if (!now.at) {
    $("now-title").textContent = "No position yet";
    $("now-sub").textContent = "Waiting for the car to report";
    return;
  }
  const since = now.since ? new Date(now.since) : null;
  const charge = now.charge;
  $("now-dot").className = "dot " + (now.driving ? "driving" : charge ? "charging" : "parked");
  $("now-title").textContent = now.driving ? (now.heading ? "Driving to " + now.heading : "Driving") : (charge ? "Charging at " : "Parked at ") + title(now);
  // A change in charging shows in the overlay cards at once.
  if (!!charge !== state.wasCharging) { state.wasCharging = !!charge; refreshVitals(); }
  const left = now.driving && now.minutes != null ? " · " + (now.miles != null ? miles(now.miles * 1609.344) + ", " : "") + duration(now.minutes * 60) + " to go" : "";
  $("now-sub").textContent = since ? "since " + (startOfDay(since) < startOfDay(new Date()) ? fmtShort.format(since) + " " : "") + fmtTime.format(since) + (left || " · " + duration((Date.now() - since) / 1000)) : "";
  const extra = now.driving
    ? [now.arrive != null ? "Arrive with " + Math.round(now.arrive) + "%" : "", now.delay >= 1 ? Math.round(now.delay) + " min traffic delay" : ""].filter(Boolean).join(" · ")
    : charge ? [charge.battery != null ? Math.round(charge.battery) + "%" + (charge.limit != null ? " → " + Math.round(charge.limit) + "%" : "") : "", charge.power ? Math.round(charge.power) + " kW" : "", charge.hoursLeft ? duration(charge.hoursLeft * 3600) + " left" : ""].filter(Boolean).join(" · ") : "";
  $("now-extra").hidden = !extra;
  $("now-extra").textContent = extra;
  // The car has this spot saved, but not under a name it shares.
  $("name-here").hidden = !now.suggest;
  $("name-here").textContent = now.suggest === "Work" ? "The car has this saved as Work. Name it here" : "The car has this saved as a favorite. Name it here";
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
  if (SHARED) {
    try { drives = await getJSON("api/drives"); } catch (err) { $("count").textContent = "Could not load"; return; }
    state.drives = drives;
    state.charges = [];
    await ready;
    render();
    drawRoutes(drives);
    return fit(drives);
  }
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
    drawRoutes(shown());
    placeCar();
    // A drive under way is framed with its destination instead.
    if (!(state.range === "recent" && state.now && state.now.driving && state.now.dest)) fit(shown());
  } else if ($("player").hidden) { drawRoutes(shown()); placeCar(); }
}

function render() {
  $("feed-view").dataset.tab = state.tab;
  $("play-all").hidden = true;
  $("list").replaceChildren();
  $("self-line").hidden = true;
  ({ activity: renderFeed, charging: renderCharges, totals: renderTotals, car: renderCar, plan: renderPlan, insights: renderInsights })[state.tab]();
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
function fahrenheit(c) { return U.temperature === "C" ? Math.round(c * 2) / 2 + "°C" : Math.round(c * 9 / 5 + 32) + "°F"; }
// Energy per mile over the drives whose energy use is known.
function efficiency(drives) {
  const known = drives.filter((d) => d.energyUsed && d.meters > 800);
  const m = known.reduce((s, d) => s + d.meters, 0);
  return m ? perDistance(known.reduce((s, d) => s + d.energyUsed, 0), m) : "";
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
  const actions = el(`<div class="plan-actions"><button class="chip primary"></button><button class="chip">Send whole trip</button><button class="chip">Free stalls near the car</button><button class="chip">Clear</button></div>`);
  const [send, whole, stalls, clear] = actions.children;
  send.classList.add("needs-nav");
  whole.classList.add("needs-nav");
  stalls.classList.add("needs-sender");
  stalls.addEventListener("click", async () => {
    drawStatus("Asking Tesla. A sleeping car is woken first, which can take half a minute.");
    try {
      const res = await call("api/nearby");
      if (!res.ok) throw new Error((await res.text()).trim() || res.status);
      const sites = await res.json();
      document.querySelectorAll(".near").forEach((n) => n.remove());
      drawStatus(sites.length ? "" : "Tesla lists no Superchargers near the car");
      for (const c of sites) {
        const row = el(`<button class="stop near"><span class="marker"><i></i></span><span class="stop-main"><span class="stop-name"></span><span class="mono dim"></span></span></button>`);
        row.querySelector(".stop-name").textContent = c.name;
        row.querySelector(".mono").textContent = [c.closed ? "Closed" : c.total ? c.available + " of " + c.total + " free" : "", miles(c.miles * 1609.344)].filter(Boolean).join(" · ");
        row.addEventListener("click", () => openPlace({ name: "", address: c.name, lat: c.lat, lon: c.lon, saved: false }));
        $("plan-status").after(row);
      }
    } catch (err) {
      drawStatus(String(err.message || err).slice(0, 120));
    }
  });
  send.textContent = !current ? "Start trip" : current.sentAt ? "Send again" : p.some((s) => s.sentAt) ? "Send next stop" : "Start trip";
  send.disabled = !current;
  clear.disabled = !p.length;
  whole.disabled = left.length < 2;
  whole.title = "Send every stop to the car at once, in order";
  whole.addEventListener("click", async () => {
    whole.disabled = true;
    drawStatus("Sending " + left.length + " stops to the car");
    try {
      const res = await call("api/plan/send-all", { method: "POST" });
      if (!res.ok) throw new Error((await res.text()).trim() || res.status);
      state.plan = await res.json();
      drawPlan("Sent all " + left.length + " stops. If the car shows only one, the rest still follow as it parks.");
      offerClimate($("plan-status"), "Sent.");
    } catch (err) {
      drawPlan(String(err.message || err).slice(0, 120), true);
    }
  });
  send.addEventListener("click", async () => {
    send.disabled = true;
    drawStatus("Sending to the car");
    try {
      const res = await call("api/plan/send", { method: "POST" });
      if (!res.ok) throw new Error((await res.text()).trim() || res.status);
      state.plan = await res.json();
      drawPlan("Sent. Each next stop goes to the car when it parks at the one before.");
      offerClimate($("plan-status"), "Sent.");
    } catch (err) {
      drawPlan(String(err.message || err).slice(0, 120), true);
    }
  });
  clear.addEventListener("click", () => savePlan([]).catch(() => drawPlan("Could not save", true)));
  const status = el(`<p class="mono dim" id="plan-status" role="status"></p>`);
  status.textContent = message || "";
  if (bad) status.className = "mono bad";
  // A time to leave: half an hour before it the site turns the climate on
  // and puts the first stop on the car's screen.
  const leave = el(`<div class="plan-leave needs-nav"><label class="mono dim" for="leave-at">Leave at</label><input type="datetime-local" id="leave-at"><button class="chip">Set</button><button class="chip">Clear</button><p class="mono dim"></p></div>`);
  const [, when, setLeave, clearLeave, leaveNote] = leave.children;
  const showLeave = (d) => {
    const at = d.at ? new Date(d.at) : null;
    // datetime-local wants local time without a zone.
    when.value = at ? new Date(at - at.getTimezoneOffset() * 60000).toISOString().slice(0, 16) : "";
    clearLeave.disabled = !at;
    leaveNote.textContent = at ? "At " + fmtTime.format(new Date(at - 30 * 60000)) + " the climate turns on and the first stop goes to the car." : "Set a time and the car is made ready 30 minutes before: climate on, first stop on its screen.";
  };
  const putLeave = (at) => getJSON("api/plan/depart", { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ at }) }).then(showLeave).catch(() => { leaveNote.textContent = "Could not set that time. It must be in the future."; });
  setLeave.addEventListener("click", () => { if (when.value) putLeave(new Date(when.value).toISOString()); else when.focus(); });
  clearLeave.addEventListener("click", () => putLeave(null));
  getJSON("api/plan/depart").then(showLeave).catch(() => {});
  list.append(actions, status);
  if (p.length) list.append(leave);

  p.forEach((s, i) => {
    const row = el(`<div class="plan-stop${s.arrivedAt ? " reached" : ""}"><span class="n">${i + 1}</span><span class="stop-main"><span class="stop-name"></span><span class="mono dim"></span></span></div>`);
    row.querySelector(".stop-name").textContent = s.charge ? "Charge in " + (s.address.split(",").slice(-2).join(",").trim() || s.name) : s.name;
    row.querySelector(".mono").textContent = s.arrivedAt ? "Reached " + fmtTime.format(new Date(s.arrivedAt)) : s.sentAt ? "On the car's screen since " + fmtTime.format(new Date(s.sentAt)) : s === current ? "Next" : "Waiting";
    const move = (to) => { const next = [...p]; next.splice(to, 0, ...next.splice(i, 1)); savePlan(next).catch(() => drawPlan("Could not save", true)); };
    const up = iconButton("up", "Move " + s.name + " earlier"), down = iconButton("down", "Move " + s.name + " later"), remove = iconButton("remove", "Remove " + s.name);
    up.disabled = i === 0;
    down.disabled = i === p.length - 1;
    up.addEventListener("click", () => move(i - 1));
    down.addEventListener("click", () => move(i + 1));
    remove.addEventListener("click", () => savePlan(p.filter((o) => o !== s)).catch(() => drawPlan("Could not save", true)));
    row.querySelector(".stop-main").addEventListener("click", () => map.flyTo({ center: [s.lon, s.lat], zoom: Math.max(map.getZoom(), 13), duration: reducedMotion ? 0 : 900 }));
    // A charging stop is placed by the site and follows the stops around it.
    if (s.charge) row.classList.add("auto"); else row.append(up, down, remove);
    row.dataset.stop = s.id;
    list.append(row);
  });
  // The drive to each stop still ahead, from the router at home. It only
  // knows the region it was built for, so a leg can be missing.
  if (left.length) getJSON("api/plan/legs").then((legs) => {
    if (state.plan !== p || state.tab !== "plan") return;
    let meters = 0, secs = 0, known = 0;
    for (const s of left) {
      const leg = legs[s.id], line = list.querySelector(`[data-stop="${s.id}"] .mono`);
      if (!leg || !line) continue;
      line.textContent += " · " + miles(leg.meters) + ", " + duration(leg.seconds);
      meters += leg.meters; secs += leg.seconds; known++;
      if (leg.arrive == null) continue;
      // An estimate from the car's own energy use on recent drives.
      const low = leg.arrive < 10;
      line.append(el(`<span class="${low ? "low" : ""}"> · ${leg.arrive < 0 ? "out of range" : "arrive about " + Math.round(leg.arrive) + "%"}</span>`));
      if (leg.chargeTo) {
        line.append(" · charge to " + Math.round(leg.chargeTo) + "%, about " + duration(leg.chargeMinutes * 60));
        secs += leg.chargeMinutes * 60;
      }
      const warn = low ? "No Supercharger found in reach on the way here" : leg.stranded ? "You can get here, but would arrive with too little charge to reach a Supercharger" : "";
      if (warn) line.closest("[data-stop]").after(Object.assign(el(`<div class="plan-charge"></div>`), { textContent: warn }));
    }
    if (known) $("totals").textContent += " · " + miles(meters) + ", " + duration(secs) + (known < left.length ? " (some legs unknown)" : "");
  }).catch(() => {});
  const saved = el(`<div class="plan-save"><input maxlength="60" placeholder="Name this trip to save it" aria-label="Name for the saved trip"><button class="chip">Save</button><select aria-label="Saved trips"><option value="">Saved trips</option></select><button class="chip">Load</button><button class="chip">Delete</button></div>`);
  const [nameBox, keep, pick, loadSaved, drop] = saved.children;
  const fill = (names) => { pick.replaceChildren(pick.firstElementChild, ...names.map((n) => Object.assign(document.createElement("option"), { value: n, textContent: n }))); };
  getJSON("api/plans").then(fill).catch(() => {});
  keep.disabled = !p.length;
  keep.addEventListener("click", () => {
    if (!nameBox.value.trim()) return nameBox.focus();
    getJSON("api/plans", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ name: nameBox.value.trim() }) }).then((names) => { fill(names); drawStatus("Saved"); }).catch(() => drawPlan("Could not save", true));
  });
  loadSaved.addEventListener("click", () => {
    if (pick.value) getJSON("api/plans/" + encodeURIComponent(pick.value) + "/load", { method: "POST" }).then((stops) => { state.plan = stops; drawPlan("Loaded " + pick.value); }).catch(() => drawPlan("Could not load", true));
  });
  drop.addEventListener("click", () => {
    if (pick.value) getJSON("api/plans/" + encodeURIComponent(pick.value), { method: "DELETE" }).then(fill).catch(() => drawPlan("Could not delete", true));
  });
  list.append(el(`<div class="section mono dim">Saved trips</div>`), saved);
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
ready.then(loadChargers);

// Businesses in view, drawn by the map itself so labels that would overlap
// are left out, the way any map thins its place names. Shown only zoomed in
// to a neighborhood.
let businessRequest = 0;
async function loadBusinesses() {
  const mine = ++businessRequest;
  let found = [];
  const b = map.getBounds();
  if (state.businesses && map.getZoom() >= 14) {
    try { found = await getJSON("api/businesses?bbox=" + [b.getWest(), b.getSouth(), b.getEast(), b.getNorth()].map((v) => v.toFixed(4)).join(",")); } catch (err) { found = []; }
  }
  if (mine !== businessRequest) return;
  map.getSource("businesses").setData({ type: "FeatureCollection", features: found.map((h) => ({ type: "Feature", geometry: { type: "Point", coordinates: [h.lon, h.lat] }, properties: h })) });
}
ready.then(() => {
  map.addSource("businesses", { type: "geojson", data: { type: "FeatureCollection", features: [] } });
  map.addLayer({
    id: "businesses", type: "symbol", source: "businesses",
    layout: { "text-field": ["get", "name"], "text-font": ["Noto Sans Regular"], "text-size": 11, "text-anchor": "top", "text-offset": [0, 0.5], "text-max-width": 8, "text-optional": false, "icon-optional": true },
    paint: { "text-color": mix(T.dim, T.text, 0.4), "text-halo-color": T.bg, "text-halo-width": 1.2 },
  });
  map.addLayer({ id: "business-dots", type: "circle", source: "businesses", paint: { "circle-radius": 3, "circle-color": mix(T.accent, T.text, 0.3), "circle-stroke-color": T.bg, "circle-stroke-width": 1 } }, "businesses");
  const open = (h) => {
    drop.setLngLat([h.lon, h.lat]).addTo(map);
    openPlace({ name: "", address: [h.name, h.detail].filter(Boolean).join(", "), lat: h.lat, lon: h.lon, saved: false, category: h.category, phone: h.phone, website: h.website });
  };
  // Dots crowd together where their names cannot all be drawn, so a click
  // takes every business under the finger: one opens, several are listed.
  let listed = null;
  map.on("click", (e) => {
    listed?.remove();
    const r = 16, seen = new Set();
    const under = map.queryRenderedFeatures([[e.point.x - r, e.point.y - r], [e.point.x + r, e.point.y + r]], { layers: ["businesses", "business-dots"] })
      .map((f) => f.properties)
      .filter((h) => !seen.has(h.name + h.lat + h.lon) && seen.add(h.name + h.lat + h.lon))
      .sort((p, q) => apart({ lat: e.lngLat.lat, lon: e.lngLat.lng }, p) - apart({ lat: e.lngLat.lat, lon: e.lngLat.lng }, q));
    if (under.length === 1) return open(under[0]);
    if (!under.length) return;
    const list = el(`<div role="listbox" aria-label="Businesses here"></div>`);
    for (const h of under) {
      const b = el(`<button class="result" role="option"><b></b><span></span></button>`);
      b.querySelector("b").textContent = h.name;
      b.querySelector("span").textContent = h.category || h.detail || "";
      b.addEventListener("click", () => { listed?.remove(); open(h); });
      list.append(b);
    }
    listed = new maplibregl.Popup({ closeButton: false, maxWidth: "280px", className: "biz-pop" }).setLngLat(e.lngLat).setDOMContent(list).addTo(map);
  });
  for (const id of ["businesses", "business-dots"]) {
    map.on("mouseenter", id, () => { map.getCanvas().style.cursor = "pointer"; });
    map.on("mouseleave", id, () => { map.getCanvas().style.cursor = ""; });
  }
  map.on("moveend", () => { if (state.businesses) loadBusinesses(); });
  loadBusinesses();
});

// The theme, picked per device from the presets. The map is drawn from the
// theme at load, so a change starts the page again.
for (const [key, t] of Object.entries(THEMES)) {
  const b = el(`<button class="swatch" role="radio"></button>`);
  b.title = t.name;
  b.setAttribute("aria-label", t.name + " theme");
  b.setAttribute("aria-checked", key === themeName);
  b.style.background = `linear-gradient(135deg, ${t.bg} 50%, ${t.accent} 50%)`;
  b.addEventListener("click", () => { localStorage.setItem("theme", key); location.reload(); });
  $("themes").append(b);
}
// The site's own default theme and accent, set where it is installed, apply
// to a device that has not picked a theme itself.
function siteTheme(name, accent) {
  const was = [localStorage.getItem("theme.default") || "", localStorage.getItem("theme.accent") || ""];
  if (was[0] === (name || "") && was[1] === (accent || "")) return;
  localStorage.setItem("theme.default", name || "");
  localStorage.setItem("theme.accent", accent || "");
  if (was[1] !== (accent || "") || (!localStorage.getItem("theme") && THEMES[name || "midnight"] && (name || "midnight") !== themeName)) location.reload();
}

// The layers button: each overlay can be shown or hidden.
$("layers").addEventListener("click", () => {
  const open = $("layer-menu").hidden;
  $("layer-menu").hidden = !open;
  $("layers").setAttribute("aria-expanded", open);
});
document.querySelectorAll("[data-layer]").forEach((b) => {
  const key = b.dataset.layer;
  b.setAttribute("aria-pressed", !!state[key]);
  b.addEventListener("click", () => {
    state[key] = !state[key];
    localStorage.setItem("layer." + key, state[key] ? "on" : "off");
    b.setAttribute("aria-pressed", state[key]);
    if (key === "chargers") loadChargers();
    else if (key === "businesses") loadBusinesses();
    else $("vitals").hidden = !state.vehicle || !$("vitals").children.length;
  });
});

// After a destination goes to the car, a trip is about to start: ask once
// whether to start climate too. Nothing is asked when it already runs or
// the car is being driven.
function offerClimate(status, sent) {
  if (state.climateOn || (state.now && state.now.driving)) return;
  const ask = $("ask-climate");
  ask.returnValue = "no";
  ask.addEventListener("close", () => {
    if (ask.returnValue === "yes") command(status, { action: "climate_on" }, sent + " Climate is on.");
  }, { once: true });
  ask.showModal();
}

// Sends one command to the car and reports the outcome in a status line.
async function command(status, body, done) {
  status.className = "mono dim";
  status.textContent = "Sending to the car";
  try {
    const res = await call("api/command", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
    if (!res.ok) throw new Error((await res.text()).trim() || res.status);
    status.textContent = done;
    setTimeout(refreshVitals, 5000);
    return true;
  } catch (err) {
    status.className = "mono bad";
    status.textContent = String(err.message || err).slice(0, 140);
    return false;
  }
}

// Climate on and off and the cabin temperature, sent to the car.
function climateControl() {
  const box = el(`<div class="charge-control"><label class="mono dim" for="cabin-temp">Cabin temperature</label><div class="limit-row"><span class="slider"><input id="cabin-temp" type="range"><span class="ends mono dim"><span></span><span></span></span></span><b></b><button class="chip primary">Set</button></div><p class="mono dim" role="status"></p></div>`);
  box.classList.add("needs-commands");
  const slider = box.querySelector("input"), shown = box.querySelector("b"), status = box.querySelector("p");
  const set = box.querySelector("button");
  const metric = U.temperature === "C", unit = metric ? "°C" : "°F";
  Object.assign(slider, metric ? { min: 15, max: 28, step: 0.5 } : { min: 60, max: 82, step: 1 });
  box.querySelectorAll(".ends span").forEach((s, i) => { s.textContent = [slider.min, slider.max][i] + unit; });
  const show = () => { shown.textContent = slider.value + unit; };
  // The target is kept in Celsius, as the car takes it, in half degrees.
  const celsius = () => (metric ? +slider.value : Math.round((slider.value - 32) * 5 / 9 * 2) / 2);
  slider.value = state.cabinTarget == null ? (metric ? 21 : 70) : metric ? state.cabinTarget : Math.round(state.cabinTarget * 9 / 5 + 32);
  show();
  slider.addEventListener("input", show);
  set.addEventListener("click", async () => { if (await command(status, { action: "temp", celsius: celsius() }, "Temperature set to " + slider.value + unit)) state.cabinTarget = celsius(); });

  // The rest of the climate controls. What the car last reported is shown,
  // where it reports it.
  const r = state.car || {};
  const level = (k) => (typeof r[k] === "number" ? r[k] : 0);
  // A switch, with its label on the same line.
  const toggle = (label, on, send) => {
    const line = el(`<div class="pick"><span></span><button class="switch" role="switch"></button></div>`);
    const b = line.lastChild;
    line.firstChild.textContent = label;
    b.setAttribute("aria-label", label);
    b.setAttribute("aria-checked", !!on);
    b.addEventListener("click", async () => {
      const want = b.getAttribute("aria-checked") !== "true";
      if (await command(status, send(want), label + (want ? " on" : " off"))) b.setAttribute("aria-checked", want);
    });
    return line;
  };
  // One choice out of a few, on the line under its label.
  const choice = (label, names, current, send) => {
    const line = el(`<div class="pick stack"><span></span><span class="seg"></span></div>`);
    line.firstChild.textContent = label;
    names.forEach((name, n) => {
      const b = el(`<button></button>`);
      b.textContent = name;
      b.setAttribute("aria-pressed", current === n);
      b.addEventListener("click", async () => {
        if (!(await command(status, send(n), label + ": " + name))) return;
        line.querySelectorAll("button").forEach((o) => o.setAttribute("aria-pressed", o === b));
      });
      line.lastChild.append(b);
    });
    return line;
  };

  // The seats, laid out as they sit in the car. A seat is off, heated,
  // cooled or left to the car, never two at once, so each has one setting:
  // pick a seat, then what it should do.
  const seats = [
    { id: 0, name: "Driver", heat: "SeatHeaterLeft", cool: "ClimateSeatCoolingFrontLeft", front: true },
    { id: 1, name: "Passenger", heat: "SeatHeaterRight", cool: "ClimateSeatCoolingFrontRight", front: true },
    { id: 2, name: "Rear left", heat: "SeatHeaterRearLeft" },
    { id: 4, name: "Rear middle", heat: "SeatHeaterRearCenter" },
    { id: 5, name: "Rear right", heat: "SeatHeaterRearRight" },
  ];
  for (const s of seats) {
    s.mode = level(s.heat) ? "heat" : s.cool && level(s.cool) ? "cool" : "off";
    s.level = level(s.heat) || (s.cool && level(s.cool)) || 2;
  }
  const strength = ["", "Low", "Med", "High"];
  const says = (s) => ({ off: "Off", auto: "Auto", heat: "Heat · " + strength[s.level], cool: "Cool · " + strength[s.level] }[s.mode]);
  const cabin = el(`<div class="seats"><div class="seat-grid" role="radiogroup" aria-label="Seat"></div><div class="seat-edit"></div></div>`);
  const [grid, edit] = cabin.children;
  let picked = seats[0];
  // Whatever the seat is doing now is switched off before the new setting,
  // since the car keeps heat, cooling and auto as separate switches.
  const apply = async (s, mode, lvl) => {
    const sends = [];
    if (s.mode === "heat" && mode !== "heat") sends.push({ action: "seat_heat", seat: s.id, level: 0 });
    if (s.mode === "cool" && mode !== "cool") sends.push({ action: "seat_cool", seat: s.id, level: 0 });
    if (s.mode === "auto" && mode !== "auto") sends.push({ action: "seat_auto", seat: s.id, on: false });
    if (mode === "heat") sends.push({ action: "seat_heat", seat: s.id, level: lvl });
    if (mode === "cool") sends.push({ action: "seat_cool", seat: s.id, level: lvl });
    if (mode === "auto") sends.push({ action: "seat_auto", seat: s.id, on: true });
    for (const body of sends) if (!(await command(status, body, s.name + " seat: " + says({ mode, level: lvl })))) return;
    s.mode = mode;
    s.level = lvl;
    draw();
  };
  const draw = () => {
    grid.replaceChildren(...seats.map((s) => {
      const b = el(`<button class="seat" role="radio"><b></b><span class="mono"></span></button>`);
      b.classList.toggle("front", !!s.front);
      b.dataset.mode = s.mode;
      b.setAttribute("aria-checked", s === picked);
      b.firstChild.textContent = s.name;
      b.lastChild.textContent = says(s);
      b.addEventListener("click", () => { picked = s; draw(); });
      return b;
    }));
    const modes = el(`<span class="seg" role="group"></span>`), levels = el(`<span class="seg" role="group" aria-label="Strength"></span>`);
    modes.setAttribute("aria-label", picked.name + " seat");
    for (const [mode, name] of [["off", "Off"], ["heat", "Heat"], ...(picked.front ? [["cool", "Cool"], ["auto", "Auto"]] : [])]) {
      const b = el(`<button></button>`);
      b.textContent = name;
      b.setAttribute("aria-pressed", picked.mode === mode);
      b.addEventListener("click", () => apply(picked, mode, picked.level));
      modes.append(b);
    }
    [1, 2, 3].forEach((n) => {
      const b = el(`<button></button>`);
      b.textContent = strength[n];
      b.setAttribute("aria-pressed", picked.level === n);
      b.addEventListener("click", () => apply(picked, picked.mode, n));
      levels.append(b);
    });
    levels.hidden = picked.mode !== "heat" && picked.mode !== "cool";
    edit.replaceChildren(modes, levels);
  };
  draw();

  const more = el(`<details class="more"><summary class="mono dim">Seats and cabin</summary></details>`);
  more.append(
    cabin,
    toggle("Steering wheel heat", level("HvacSteeringWheelHeatLevel") > 0, (on) => ({ action: "wheel_heat", on })),
    toggle("Defrost", r.DefrostMode && r.DefrostMode !== "DefrostModeStateOff", (on) => ({ action: "defrost", on })),
    toggle("Cabin overheat protection", r.CabinOverheatProtectionMode && r.CabinOverheatProtectionMode !== "CabinOverheatProtectionModeStateOff", (on) => ({ action: "overheat", on })),
    choice("Keep climate on after leaving", ["Off", "Keep", "Dog", "Camp"], { ClimateKeeperModeStateOff: 0, ClimateKeeperModeStateOn: 1, ClimateKeeperModeStateDog: 2, ClimateKeeperModeStateParty: 3 }[r.ClimateKeeperMode], (n) => ({ action: "keep", level: n })),
  );
  const guard = toggle("Sentry mode", r.SentryMode && r.SentryMode !== "SentryModeStateOff", (on) => ({ action: "sentry", on }));
  const power = toggle("Climate", state.climateOn, (on) => ({ action: on ? "climate_on" : "climate_off" }));
  status.before(power, guard, more);
  return box;
}

// Locks, trunks, windows, lights and horn. The ones that open the car ask
// first.
function bodyControl() {
  const r = state.car || {};
  const box = el(`<div class="charge-control needs-commands"><div class="pick"><span>Locked</span><button class="switch" role="switch" aria-label="Locked"></button></div><details class="more"><summary class="mono dim">Trunks, windows and more</summary><div class="plan-actions"></div></details><p class="mono dim" role="status"></p></div>`);
  const lock = box.querySelector(".switch"), status = box.querySelector("p"), row = box.querySelector(".plan-actions");
  lock.setAttribute("aria-checked", r.Locked !== false);
  lock.addEventListener("click", async () => {
    const want = lock.getAttribute("aria-checked") !== "true";
    if (!want && !confirm("Unlock the car?")) return;
    if (await command(status, { action: want ? "lock" : "unlock" }, want ? "Locked" : "Unlocked")) lock.setAttribute("aria-checked", want);
  });
  for (const [label, body, done, ask] of [
    ["Open trunk", { action: "trunk", which: "rear" }, "Trunk opened", "Open the trunk?"],
    ["Open frunk", { action: "trunk", which: "front" }, "Frunk opened", "Open the frunk?"],
    ["Vent windows", { action: "windows", on: true }, "Windows vented", "Vent the windows?"],
    ["Close windows", { action: "windows", on: false }, "Windows closed"],
    ["Open charge port", { action: "port", on: true }, "Charge port opened"],
    ["Close charge port", { action: "port", on: false }, "Charge port closed"],
    ["Flash lights", { action: "flash" }, "Lights flashed"],
    ["Honk", { action: "honk" }, "Honked"],
  ]) {
    const b = el(`<button class="chip"></button>`);
    b.textContent = label;
    b.addEventListener("click", () => { if (!ask || confirm(ask)) command(status, body, done); });
    row.append(b);
  }
  return box;
}

// The charge limit and start and stop, sent to the car. The limit shown is
// the car's last report.
function chargeControl() {
  const box = el(`<div class="charge-control"><label class="mono dim" for="limit">Charge limit</label><div class="limit-row"><span class="slider"><input id="limit" type="range" min="50" max="100" step="1"><span class="ends mono dim"><span>50%</span><span>100%</span></span></span><b></b><button class="chip primary">Set</button></div><div class="plan-actions"><button class="chip">Start charging</button><button class="chip">Stop charging</button></div><p class="mono dim" role="status"></p></div>`);
  box.classList.add("needs-charging");
  const slider = box.querySelector("input"), shown = box.querySelector("b"), status = box.querySelector("p");
  const [set, start, stop] = box.querySelectorAll("button");
  const show = () => { shown.textContent = slider.value + "%"; };
  slider.value = state.limit ?? 80;
  show();
  slider.addEventListener("input", show);
  set.addEventListener("click", async () => { if (await command(status, { action: "limit", percent: +slider.value }, "Limit set to " + slider.value + "%")) state.limit = +slider.value; });
  start.addEventListener("click", () => command(status, { action: "start" }, "Charging started"));
  stop.addEventListener("click", () => command(status, { action: "stop" }, "Charging stopped"));
  // The charging current, up to what the charger and cable allow.
  const r = state.car || {}, most = typeof r.ChargeCurrentRequestMax === "number" && r.ChargeCurrentRequestMax >= 5 ? Math.round(r.ChargeCurrentRequestMax) : 48;
  const amps = el(`<div class="limit-row"><span class="slider"><input type="range" min="5" max="${most}" step="1" aria-label="Charging current"><span class="ends mono dim"><span>5 A</span><span>${most} A</span></span></span><b></b><button class="chip primary">Set</button></div>`);
  const current = amps.querySelector("input"), reads = amps.querySelector("b");
  current.value = typeof r.ChargeCurrentRequest === "number" ? Math.round(r.ChargeCurrentRequest) : most;
  const showAmps = () => { reads.textContent = current.value + " A"; };
  showAmps();
  current.addEventListener("input", showAmps);
  amps.querySelector("button").addEventListener("click", () => command(status, { action: "amps", amps: +current.value }, "Charging current set to " + current.value + " A"));
  // Charging that waits for a set time of night, as the car's own schedule.
  const waits = r.ScheduledChargingMode && r.ScheduledChargingMode !== "ScheduledChargingModeOff";
  const plan = el(`<div class="plan-leave"><label class="mono dim" for="charge-at">Start charging at</label><input type="time" id="charge-at" value="00:00"><button class="chip">Set</button><button class="chip">Off</button><span class="mono dim"></span></div>`);
  const [, at, setAt, offAt, note] = plan.children;
  note.textContent = r.ScheduledChargingMode ? (waits ? "on" : "off") : "";
  const minutes = () => { const [h, m] = at.value.split(":").map(Number); return h * 60 + m; };
  setAt.addEventListener("click", () => { if (at.value) command(status, { action: "schedule", on: true, minutes: minutes() }, "Charging waits until " + at.value).then((ok) => { if (ok) note.textContent = "on"; }); });
  offAt.addEventListener("click", () => command(status, { action: "schedule", on: false, minutes: 0 }, "Charging starts when plugged in").then((ok) => { if (ok) note.textContent = "off"; }));
  status.before(plan);
  status.before(el(`<label class="mono dim">Charging current</label>`), amps);
  return box;
}

function renderCharges() {
  const c = state.charges, list = $("list");
  $("count").textContent = c.length ? c.length + (c.length === 1 ? " charge" : " charges") : "No charging";
  const cost = c.reduce((s, x) => s + (x.cost || 0), 0);
  $("totals").textContent = c.length ? kwh(c.reduce((s, x) => s + x.added, 0)) + " added" + (c.some((x) => x.cost != null) ? " · " + money(cost) : "") : "Nothing recorded in this range";
  list.append(chargeControl());
  let lastDay = "";
  for (const x of [...c].reverse()) {
    const start = new Date(x.start), end = x.end ? new Date(x.end) : null;
    if (dayLabel(start) !== lastDay) list.append(el(`<div class="day mono dim">${(lastDay = dayLabel(start))}</div>`));
    const row = el(`<button class="stop"><span class="marker"><i></i></span><span class="stop-main"><span class="stop-name"></span><span class="mono dim"></span><span class="mono dim"></span></span></button>`);
    const lines = row.querySelectorAll(".stop-main span");
    lines[0].textContent = x.place.lat ? title(x.place) : "Unknown place";
    lines[1].textContent = fmtTime.format(start) + (end ? " – " + fmtTime.format(end) + " · " + duration((end - start) / 1000) : " · charging now");
    lines[2].textContent = ["+" + kwh(x.added), x.batteryStart != null && x.batteryEnd != null ? Math.round(x.batteryStart) + "% → " + Math.round(x.batteryEnd) + "%" : "", x.power ? (x.fast ? "fast · " : "") + Math.round(x.power) + " kW" : "", x.cost != null ? money(x.cost) : ""].filter(Boolean).join(" · ");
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
    stat("Charged", c.length ? kwh(c.reduce((s, x) => s + x.added, 0)) : "0 kWh", c.length + (c.length === 1 ? " session" : " sessions") + (c.some((x) => x.cost != null) ? " · " + money(c.reduce((s, x) => s + (x.cost || 0), 0)) : "")),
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
  file.href = "api/export?" + new URLSearchParams({ from: from.toISOString(), to: to.toISOString(), ...(CAR ? { car: CAR } : {}) });
  // Sharing: a link that shows these drives to anyone who has it.
  const sharing = el(`<div class="sharing"><div class="section mono dim">Share</div><div class="plan-actions"><button class="chip">Share these drives for 7 days</button></div><div class="links"></div></div>`);
  const drawLinks = (links) => sharing.querySelector(".links").replaceChildren(...links.map((s) => {
    const row = el(`<div class="link"><input readonly aria-label="Share link"><button class="chip">Copy</button><button class="chip">Revoke</button><span class="mono dim"></span></div>`);
    const [box, copy, revoke, note] = row.children;
    box.value = location.origin + "/s/" + s.token + "/";
    note.textContent = fmtShort.format(new Date(s.from)) + " – " + fmtShort.format(new Date(s.to)) + " · works until " + fmtShort.format(new Date(s.expires));
    copy.addEventListener("click", () => navigator.clipboard.writeText(box.value).then(() => { copy.textContent = "Copied"; }, () => box.select()));
    revoke.addEventListener("click", () => call("api/shares/" + s.token, { method: "DELETE" }).then(() => getJSON("api/shares")).then(drawLinks).catch(() => {}));
    return row;
  }));
  sharing.querySelector(".chip").disabled = !d.length;
  sharing.querySelector(".chip").addEventListener("click", () => getJSON("api/shares", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ from: from.toISOString(), to: to.toISOString(), days: 7 }) }).then(() => getJSON("api/shares")).then(drawLinks).catch(() => {}));
  getJSON("api/shares").then(drawLinks).catch(() => {});
  const gpx = el(`<a class="chip export" download="drives.gpx">Export the routes (GPX)</a>`);
  gpx.href = file.href + "&format=gpx";
  file.textContent = "Export these drives (CSV)";
  if (state.range === "day") return list.append(file, gpx, sharing);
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
  list.append(el(`<div class="section mono dim">By day</div>`), cal, file, gpx, sharing);
}

// The car's figures an owner checks most, kept above the feed: battery and
// range, charging, tires, temperature.
async function refreshVitals() {
  let car;
  try { car = await getJSON("api/car"); } catch (err) { return; }
  const r = car.readings, num = (k) => (typeof r[k] === "number" ? r[k] : null);
  state.car = r;
  const cells = [];
  const icons = {
    Battery: '<rect x="1.5" y="4.5" width="11" height="7" rx="2"/><path d="M14.5 7 V9" stroke-linecap="round"/>',
    Charging: '<path d="M9 1.5 L4 9 H7.5 L7 14.5 L12 7 H8.5 Z" fill="currentColor" stroke="none"/>',
    Tires: '<circle cx="8" cy="8" r="6"/><circle cx="8" cy="8" r="2"/>',
    Cabin: '<path d="M6.5 9.5 V3.5 a1.5 1.5 0 0 1 3 0 V9.5 a3 3 0 1 1 -3 0 Z"/>',
    Doors: '<rect x="3.5" y="7" width="9" height="6.5" rx="1.5"/><path d="M5.5 7 V5 a2.5 2.5 0 0 1 5 0 V7"/>',
  };
  // One segment of the status bar: an icon, the figure, and a quiet note.
  const cell = (label, value, note, warn) => {
    const c = el(`<div class="vital"><svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round">${icons[label]}</svg><b></b><span class="dim"></span></div>`);
    c.children[1].textContent = value;
    c.children[2].textContent = note || "";
    c.setAttribute("aria-label", [label, value, note].filter(Boolean).join(", "));
    c.title = label;
    c.classList.toggle("warn", !!warn);
    cells.push(c);
  };
  if (num("ChargeLimitSoc") != null) state.limit = Math.round(num("ChargeLimitSoc"));
  // Makes the newest card a button that opens the tab holding its controls.
  const opens = (tab, hint) => {
    const c = cells[cells.length - 1];
    c.setAttribute("role", "button");
    c.tabIndex = 0;
    c.title = hint;
    c.addEventListener("click", () => {
      $("side").setAttribute("data-open", "");
      document.querySelector(`.tabs [data-tab="${tab}"]`).click();
    });
    c.addEventListener("keydown", (e) => { if (e.key === "Enter") c.click(); });
  };
  const battery = num("BatteryLevel");
  if (battery != null) cell("Battery", Math.round(battery) + "%", num("RatedRange") != null ? far(num("RatedRange")) : "", battery < 20);
  const charge = { DetailedChargeStateCharging: "Charging", DetailedChargeStateStarting: "Starting", DetailedChargeStateComplete: "Charged", DetailedChargeStateStopped: "Plugged in", DetailedChargeStateNoPower: "No power", DetailedChargeStateDisconnected: "Unplugged" }[r.DetailedChargeState];
  if (charge) {
    const power = (num("ACChargingPower") || 0) + (num("DCChargingPower") || 0), left = num("TimeToFullCharge");
    const note = charge === "Charging" ? [power ? Math.round(power) + " kW" : "", left ? duration(left * 3600) + " left" : ""].filter(Boolean).join(" · ") : num("ChargeLimitSoc") != null ? "limit " + Math.round(num("ChargeLimitSoc")) + "%" : "";
    cell("Charging", charge, note);
    opens("charging", "Charging and the charge limit");
  }
  // The car reports tire pressure in bar.
  const tires = ["Fl", "Fr", "Rl", "Rr"].map((k) => num("TpmsPressure" + k)).filter((v) => v != null);
  if (tires.length) {
    const want = num("TpmsRecommendedFront"), low = Math.min(...tires);
    const high = pressure(Math.max(...tires));
    cell("Tires", pressure(low) === high ? high : pressure(low).split(" ")[0] + "–" + high, "", want && low < want * 0.85);
  }
  if (num("HvacLeftTemperatureRequest") != null) state.cabinTarget = num("HvacLeftTemperatureRequest");
  if (num("InsideTemp") != null || num("OutsideTemp") != null) {
    state.climateOn = !!r.HvacPower && r.HvacPower !== "HvacPowerStateOff";
    const climate = { HvacPowerStateOn: "climate on", HvacPowerStatePrecondition: "preconditioning", HvacPowerStateOverheatProtect: "overheat protection", HvacPowerStateOff: "climate off" }[r.HvacPower];
    cell("Cabin", num("InsideTemp") != null ? fahrenheit(num("InsideTemp")) : "No data", [climate, num("OutsideTemp") != null ? fahrenheit(num("OutsideTemp")) + " out" : ""].filter(Boolean).join(" · "));
    opens("car", "Climate control");
  }
  const sentry = r.SentryMode ? (r.SentryMode === "SentryModeStateOff" ? "sentry off" : "sentry on") : "";
  if (typeof r.Locked === "boolean") { cell("Doors", r.Locked ? "Locked" : "Unlocked", sentry, !r.Locked); opens("car", "Sentry mode"); }
  $("vitals").replaceChildren(...cells);
  $("vitals").hidden = !cells.length || !state.vehicle;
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
  show("Parked drain", car.drainPerDay != null ? car.drainPerDay.toFixed(1) + "% a day" : "Not yet known", car.drainPerDay != null ? "last 7 days" : "needs 6 parked hours");
  show("Range", num("RatedRange") != null ? far(num("RatedRange")) : null);
  show("Odometer", num("Odometer") != null ? far(num("Odometer")) : null);
  show("Cabin", num("InsideTemp") != null ? fahrenheit(num("InsideTemp")) : null);
  show("Outside", num("OutsideTemp") != null ? fahrenheit(num("OutsideTemp")) : null);
  const psi = (k) => (num(k) != null ? pressure(num(k)) : "No data");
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
  // A downloaded update waits for the owner to say when to install it.
  const waiting = typeof r.SoftwareUpdateVersion === "string" ? r.SoftwareUpdateVersion.trim() : "";
  let update = null;
  if (waiting && waiting !== r.Version) {
    update = el(`<div class="charge-control"><label class="mono dim">Software update</label><b></b><p class="mono dim"></p><div class="plan-leave needs-commands"><button class="chip primary">Install now</button><button class="chip">Cancel</button><label class="mono dim" for="install-at">Or install at</label><input type="time" id="install-at"><button class="chip">Set</button></div><p class="mono dim" role="status"></p></div>`);
    const [now, cancel, at, then] = update.querySelectorAll("button, input"), [detail, said] = update.querySelectorAll("p");
    update.querySelector("b").textContent = waiting;
    // The car reports 1% installed when no install has started.
    const pct = (k) => (typeof r[k] === "number" && r[k] > 1 && r[k] < 100 ? Math.round(r[k]) + "%" : "");
    const set = typeof r.SoftwareUpdateScheduledStartTime === "number" && r.SoftwareUpdateScheduledStartTime > Date.now() / 1000 ? new Date(r.SoftwareUpdateScheduledStartTime * 1000) : null;
    detail.textContent = [pct("SoftwareUpdateDownloadPercentComplete") && "downloading " + pct("SoftwareUpdateDownloadPercentComplete"), pct("SoftwareUpdateInstallationPercentComplete") && "installing " + pct("SoftwareUpdateInstallationPercentComplete"), set && "installs " + dayLabel(set) + " " + fmtTime.format(set), typeof r.SoftwareUpdateExpectedDurationMinutes === "number" && r.SoftwareUpdateExpectedDurationMinutes > 0 && "takes about " + Math.round(r.SoftwareUpdateExpectedDurationMinutes) + " min"].filter(Boolean).join(" · ") || "Ready to install. The car cannot be driven while it installs.";
    now.addEventListener("click", () => command(said, { action: "update", minutes: 2 }, "Installing in two minutes"));
    then.addEventListener("click", () => {
      if (!at.value) return at.focus();
      // The next time the clock reads that, today or tomorrow.
      const [h, m] = at.value.split(":").map(Number), when = new Date();
      when.setHours(h, m, 0, 0);
      if (when <= new Date()) when.setDate(when.getDate() + 1);
      command(said, { action: "update", minutes: Math.round((when - new Date()) / 60000) }, "Installs " + dayLabel(when) + " " + fmtTime.format(when));
    });
    cancel.addEventListener("click", () => command(said, { action: "update_cancel" }, "Install cancelled"));
  }
  list.replaceChildren(...[climateControl(), bodyControl(), update, grid].filter(Boolean));
}

// Home is the saved place marked as home. Trips are counted from it.
function isHome(end) { return !!end.home; }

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
    const active = last === newest && state.now && state.now.driving;
    const closed = isHome(last.to) && !active;
    let into = list;
    if (grouped) {
      // The drive under way counts by where it is going.
      const stopCount = drives.filter((x) => !isHome(x === last && active && state.now.dest ? state.now.dest : x.to)).length;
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
    const stop = (end, when, at, here, battery) => {
      const day = dayLabel(at);
      if (day !== lastDay) into.append(el(`<div class="day mono dim">${day}</div>`));
      lastDay = day;
      const row = el(`<button class="stop${here ? " here" : ""}"><span class="marker"><i></i></span><span class="stop-main"><span class="stop-name"></span><span class="mono dim"></span></span></button>`);
      row.querySelector(".stop-name").textContent = title(end);
      row.querySelector(".mono").textContent = when;
      // The battery the car had at this stop.
      if (battery != null) row.append(el(`<span class="stop-battery mono${battery < 20 ? " low" : ""}">${Math.round(battery)}%</span>`));
      row.addEventListener("click", () => openPlace(end));
      into.append(row);
    };
    for (let i = drives.length - 1; i >= 0; i--) {
      const x = drives[i], after = drives[i + 1], arrive = new Date(x.end);
      const here = x === newest && state.now && !state.now.driving;
      const now = state.now;
      if (x === newest && now && now.driving && now.dest) {
        // The drive under way is listed by where it is going, like a
        // finished one, with the arrival the car expects.
        const eta = now.minutes != null ? "Arriving about " + fmtTime.format(new Date(Date.now() + now.minutes * 60000)) : "On the way now";
        stop(now.dest, eta + (now.miles != null ? " · " + miles(now.miles * 1609.344) + " to go" : ""), new Date(), false, now.arrive);
      } else if (x === newest && now && now.driving) stop(x.to, "On the way now", arrive);
      else if (after) stop(x.to, fmtTime.format(arrive) + " – " + fmtTime.format(new Date(after.start)) + " · " + duration((new Date(after.start) - arrive) / 1000), arrive, false, x.batteryEnd);
      else stop(x.to, "Arrived " + fmtTime.format(arrive) + (here ? " · here now" : ""), arrive, here, x.batteryEnd);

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
    stop(first.from, "Left " + fmtTime.format(new Date(first.start)), new Date(first.start), false, first.batteryStart);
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

// The drives drawn when nothing is selected. A chosen day or range shows
// all of its drives. The landing view shows the trip the car is out on, and
// nothing but the car once it is back home.
function shown() {
  if (SHARED || state.range !== "recent") return state.drives;
  const now = state.now;
  if (!now || (now.home && !now.driving)) return [];
  const { trips } = tripsOf(state.drives);
  return trips[trips.length - 1] || [];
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
  // Whatever lies along the bottom of the map: the player, the vehicle bar
  // and, on a phone, the feed sheet. The topmost of them bounds the view.
  const low = [$("player"), $("vitals")].filter((n) => !n.hidden && n.getClientRects().length).map((n) => n.getBoundingClientRect().top);
  if (phone.matches) low.push(side.top);
  // The first framing can come before the vehicle bar has its figures and
  // shows; its place is kept all the same.
  else if (!SHARED && $("vitals").hidden) low.push(innerHeight - 64);
  const bottom = innerHeight - Math.min(innerHeight, ...low);
  if (phone.matches) return { top: header.bottom + 30, bottom: bottom + 30, left: 40, right: 40 };
  return { top: header.bottom + 50, bottom: bottom + 50, left: side.right + 50, right: 60 };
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
  // A shared view has no place pages: it only moves the map.
  if (SHARED) return map.flyTo({ center: [spot.lon, spot.lat], zoom: Math.max(map.getZoom(), 14), duration: reducedMotion ? 0 : 900 });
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
    state.place.home = e.home;
    state.place.id = e.id;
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
  // What kind of business, and how to reach it, when the search knew.
  const contact = $("place-contact");
  contact.replaceChildren();
  if (p.category) contact.append(p.category);
  if (p.phone) {
    const a = el(`<a></a>`);
    a.href = "tel:" + p.phone.replace(/[^+\d]/g, "");
    a.textContent = p.phone;
    contact.append(a);
  }
  // The address comes from public data, so only a web link is followed.
  if (/^https?:\/\//i.test(p.website || "")) {
    const a = el(`<a target="_blank" rel="noopener noreferrer">Website</a>`);
    a.href = p.website;
    contact.append(a);
  }
  contact.hidden = !contact.childNodes.length;
  $("name-place").textContent = p.saved ? "Rename" : "Name this place";
  // Alerts hang on a saved place, so an unnamed spot has to be named first.
  $("alert").hidden = !p.saved;
  $("alert").setAttribute("aria-pressed", !!p.alert);
  $("alert").textContent = p.alert ? "Alerts on" : "Alerts off";
  $("alert").title = "Notify me when the car arrives here or leaves";
  $("home").hidden = $("forget").hidden = $("price-row").hidden = !p.saved;
  $("place-price").value = (places.find((x) => x.id === p.id) || {}).price ?? "";
  $("home").setAttribute("aria-pressed", !!p.home);
  $("home").textContent = p.home ? "Home" : "Set as home";
  $("home").title = "Trips are counted from home to home";
  $("forget").title = "Remove this saved place";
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
$("place-close").addEventListener("click", closePlace);

$("name-here").addEventListener("click", async () => {
  const now = state.now;
  await openPlace({ name: "", address: now.address, lat: now.lat, lon: now.lon, saved: false });
  $("name-form").hidden = false;
  $("place-input").value = now.suggest === "Work" ? "Work" : "";
  $("place-input").focus();
});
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
    await getJSON("api/places", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ name, lat: state.place.lat, lon: state.place.lon, alert: !!state.place.alert, home: !!state.place.home }) });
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

$("home").addEventListener("click", async () => {
  const p = state.place;
  try {
    await getJSON("api/places", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ name: p.name, lat: p.lat, lon: p.lon, alert: !!p.alert, home: !p.home }) });
  } catch (err) {
    $("send-status").className = "mono bad";
    $("send-status").textContent = "Could not change home";
    return;
  }
  p.home = !p.home;
  renderPlace();
  load(true);
});
$("forget").addEventListener("click", async () => {
  const p = state.place;
  try {
    const res = await call("api/places/" + p.id, { method: "DELETE" });
    if (!res.ok) throw new Error(res.status);
  } catch (err) {
    $("send-status").className = "mono bad";
    $("send-status").textContent = "Could not remove the place";
    return;
  }
  Object.assign(p, { name: "", saved: false, alert: false, home: false, id: 0 });
  renderPlace();
  getJSON("api/places").then((list) => { places = list; }).catch(() => {});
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
    await getJSON("api/places", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ name: p.name, lat: p.lat, lon: p.lon, alert: !p.alert, home: !!p.home }) });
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
    const res = await call("api/send", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ lat: p.lat, lon: p.lon, address: /^\d/.test(p.address || "") ? p.address : "" }) });
    if (!res.ok) throw new Error((await res.text()).trim() || res.status);
    status.textContent = "Sent. It will show on the car's screen.";
    offerClimate(status, status.textContent);
  } catch (err) {
    status.className = "mono bad";
    status.textContent = String(err.message || err).slice(0, 120);
  }
  $("send").disabled = false;
});

// --- dropping a pin -------------------------------------------------------

function dropPin(lngLat) {
  if (SHARED) return;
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
// Jumps to a drive found by search: its day, with the drive selected.
async function showDrive(found) {
  const day = startOfDay(new Date(found.start));
  state.range = "day";
  state.anchor = day;
  state.tab = "activity";
  document.querySelectorAll("[data-range]").forEach((o) => o.setAttribute("aria-pressed", o.dataset.range === "day"));
  document.querySelectorAll(".tabs [data-tab]").forEach((o) => o.setAttribute("aria-pressed", o.dataset.tab === "activity"));
  if (state.place) closePlace();
  await load();
  const d = state.drives.find((x) => x.start === found.start);
  if (d) selectDrive(d);
}

function showResults(mine, found, failed, drives = []) {
  const box = $("results");
  box.replaceChildren();
  const add = (label, items) => {
    if (!items.length) return;
    box.append(el(`<span class="mono dim">${label}</span>`));
    for (const it of items) {
      const b = el(`<button class="result" role="option"><b></b><span></span></button>`);
      b.querySelector("b").textContent = it.name;
      b.querySelector("span").textContent = it.shown || it.detail || "";
      b.addEventListener("click", () => {
        $("q").value = it.name;
        drop.setLngLat([it.lon, it.lat]).addTo(map);
        openPlace({ name: it.saved ? it.name : "", address: it.saved ? "" : [it.name, it.detail].filter(Boolean).join(", "), lat: it.lat, lon: it.lon, saved: !!it.saved, category: it.category, phone: it.phone, website: it.website });
      });
      box.append(b);
    }
  };
  add("Your places", mine);
  if (drives.length) box.append(el(`<span class="mono dim">Drives</span>`));
  for (const d of drives) {
    const b = el(`<button class="result" role="option"><b></b><span></span></button>`);
    b.querySelector("b").textContent = title(d.from) + " → " + title(d.to);
    b.querySelector("span").textContent = [fmtDayShort.format(new Date(d.start)) + " " + fmtTime.format(new Date(d.start)), miles(d.meters), d.label].filter(Boolean).join(" · ");
    b.addEventListener("click", () => { closeResults(); showDrive(d); });
    box.append(b);
  }
  // How far each result is from the middle of the map, and a plain word
  // when none is near: the map data is OpenStreetMap, which lacks some
  // businesses, and a far-off namesake is otherwise all that shows.
  const c = map.getCenter(), far = 80000;
  // Distances are from the car; "near here" is about the map in view.
  const car = state.now && state.now.lat ? state.now : { lat: c.lat, lon: c.lng };
  const away = (h) => apart(car, h);
  if (found.length && found.every((h) => apart({ lat: c.lat, lon: c.lng }, h) > far)) box.append(el(`<p class="empty">Nothing by that name near here. The map data may not have it: long-press the spot to drop a pin, then name it. Farther matches:</p>`));
  add("Addresses", found.map((h) => ({ ...h, shown: [h.detail, miles(away(h))].filter(Boolean).join(" · ") })));
  if (!mine.length && !found.length && !drives.length) box.append(el(`<p class="empty">${failed ? "Address search is not available right now." : "Nothing found."}</p>`));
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
    const c = map.getCenter(), b = map.getBounds();
    // Drives whose label, start or end matches, newest first.
    const [, drives] = await Promise.all([
      getJSON("api/search?" + new URLSearchParams({ q, lat: c.lat, lon: c.lng, view: [b.getWest(), b.getSouth(), b.getEast(), b.getNorth()].map((v) => v.toFixed(4)).join(",") })).then((r) => { found = r; }).catch(() => { failed = true; }),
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

// A pinch or a ctrl-scroll means the map, wherever on the page it lands. The
// browser would otherwise enlarge the whole page, panels and all. On the map
// itself MapLibre already handles ctrl-scroll and touch pinches.
document.addEventListener("wheel", (e) => {
  if (!e.ctrlKey) return;
  e.preventDefault();
  if (!e.target.closest("#map")) map.zoomTo(map.getZoom() - e.deltaY / 100, { duration: 0 });
}, { passive: false });
// Safari reports a trackpad pinch as gesture events, with no touches.
let pinchFrom = null, fingers = 0;
for (const t of ["touchstart", "touchend", "touchcancel"]) document.addEventListener(t, (e) => { fingers = e.touches.length; }, { passive: true });
document.addEventListener("gesturestart", (e) => { e.preventDefault(); pinchFrom = map.getZoom(); });
document.addEventListener("gesturechange", (e) => {
  e.preventDefault();
  if (pinchFrom != null && (!fingers || !e.target.closest("#map"))) map.zoomTo(pinchFrom + Math.log2(e.scale), { duration: 0 });
});
document.addEventListener("gestureend", (e) => { e.preventDefault(); pinchFrom = null; });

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
  showGraphs(drives.length === 1 ? drives[0] : null);
  $("ticks").replaceChildren(...drives.map((d) => {
    const s = document.createElement("span");
    s.style.left = (state.total ? (d.endAt / state.total) * 100 : 0) + "%";
    return s;
  }));
  fit(drives);
  seek(0);
}

// A drive's speed and battery over its length, drawn under its figures.
async function showGraphs(d) {
  document.querySelector(".graphs")?.remove();
  if (!d) return;
  let series;
  try { series = await getJSON("api/series?" + new URLSearchParams({ from: d.start, to: d.end })); } catch (err) { return; }
  if (state.playSet[0] !== d || state.playSet.length !== 1) return;
  const t0 = new Date(d.start) / 1000, span = Math.max(1, seconds(d));
  const box = el(`<div class="graphs"></div>`);
  for (const [field, label, unit, color] of [["VehicleSpeed", "Speed", km() ? " km/h" : " mph", T.accent], ["BatteryLevel", "Battery", "%", T.live]]) {
    const scale = field === "VehicleSpeed" && km() ? 1.609344 : 1;
    const pts = (series[field] || []).map(([t, v]) => [t, v * scale]);
    if (pts.length < 2) continue;
    const top = Math.max(...pts.map((p) => p[1]), 1);
    const line = pts.map(([t, v]) => ((t - t0) / span * 300).toFixed(1) + "," + (34 - (v / top) * 32).toFixed(1)).join(" ");
    const g = el(`<div class="graph"><span class="mono dim"></span><svg viewBox="0 0 300 36" preserveAspectRatio="none" role="img"><polyline fill="none" stroke="${color}" stroke-width="1.5" vector-effect="non-scaling-stroke" points="${line}"/></svg></div>`);
    g.firstChild.textContent = label + " · up to " + Math.round(top) + unit;
    g.querySelector("svg").setAttribute("aria-label", label + " over the drive, up to " + Math.round(top) + unit);
    box.append(g);
  }
  if (box.children.length) $("drive-stats").after(box);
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
    ["Average", hours ? fast(mi / hours) : ""],
    ["Top speed", d.maxSpeed != null ? fast(d.maxSpeed) : ""],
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
    const res = await call("api/labels", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ start: d.start, label }) });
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
  drawRoutes(shown());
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

if (SHARED) load();
else {
  refreshVitals();
  setInterval(refreshVitals, 60000);
  refreshNow().then(() => {
    // Parked at home there is no trip to follow, so the car itself leads.
    if (state.now && state.now.home && !state.now.driving) document.querySelector('.tabs [data-tab="car"]').click();
    load();
  });
  // The car reports its position every few seconds while it moves.
  setInterval(refreshNow, 10000);
}

// --- the car's name ---------------------------------------------------------

// Wherever the page says "the car", it says the car's own name once the car
// has reported one. Done on the finished page so every message, present and
// future, is covered, the server's replies included.
let carName = "";
const THE_CAR = /\b[Tt]he car\b/g, HAS_CAR = /\b[Tt]he car\b/;
function rename(root) {
  if (!carName) return;
  const swap = (s) => s.replace(THE_CAR, carName);
  const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  for (let n = root.nodeType === 3 ? root : walk.nextNode(); n; n = walk.nextNode()) if (HAS_CAR.test(n.nodeValue)) n.nodeValue = swap(n.nodeValue);
  if (root.nodeType !== 1) return;
  for (const e of [root, ...root.querySelectorAll("[aria-label], [title], [placeholder]")]) for (const attr of ["aria-label", "title", "placeholder"]) {
    const v = e.getAttribute && e.getAttribute(attr);
    if (v && HAS_CAR.test(v)) e.setAttribute(attr, swap(v));
  }
}
new MutationObserver((changes) => {
  for (const c of changes) {
    if (c.type === "characterData") rename(c.target);
    for (const n of c.addedNodes) rename(n);
  }
}).observe(document.body, { childList: true, subtree: true, characterData: true });

// --- who the car is ---------------------------------------------------------

// Each model is drawn in its own shape: from the side beside the name, and
// from above on the map. An unknown model gets the sedan.
//   side, glass  the body and its windows, in a 32 by 14 box with wheels at x 8 and 25
//   wide, long   the shape from above, against the sedan's
//   square       true for a body with hard corners
const wheels = "L27.8 10 A2.8 2.8 0 0 0 22.2 10 L10.8 10 A2.8 2.8 0 0 0 5.2 10 Z";
const CARS = {
  model3: { side: "M2 10 C2 8 3 7.5 6 7 L10 4 C12 2.6 14 2.2 17 2.2 C20 2.2 22 3 24.5 5.5 L28 6.5 C29.5 7 30 8 30 10 " + wheels, glass: "M11 4.7 C13 3.5 15 3.2 17 3.2 C19.5 3.2 21 3.8 23 5.6 L10.2 6.3 Z", wide: 1, long: 1 },
  models: { side: "M1.5 10 C1.5 8.2 2.5 7.6 5.5 7.2 L10.5 4.6 C12.5 3.4 14.5 3 17.5 3 C21 3 24 4.2 27 6.4 L29 6.9 C30.2 7.3 30.5 8.2 30.5 10 " + wheels, glass: "M11.3 5.2 C13 4.2 15 4 17.5 4 C20.5 4 22.8 4.9 25 6.4 L10.3 6.8 Z", wide: 1.04, long: 1.08 },
  modely: { side: "M2 10 C2 8 3 7.4 6 6.8 L10 3.2 C12 1.8 14 1.4 17.5 1.4 C21 1.4 23.5 2.4 25.5 5.2 L28 6.3 C29.5 6.8 30 8 30 10 " + wheels, glass: "M11 3.9 C13 2.7 15 2.4 17.5 2.4 C20.3 2.4 22.3 3.2 24 5.4 L10.2 6.1 Z", wide: 1.06, long: 1 },
  modelx: { side: "M1.5 10 C1.5 8 2.5 7.2 5.5 6.6 L9.5 3 C11.5 1.5 14 1.1 18 1.1 C22 1.1 25 2 26.8 5 L28.6 6.2 C30 6.7 30.5 8 30.5 10 " + wheels, glass: "M10.6 3.7 C12.6 2.4 15 2.1 18 2.1 C21.4 2.1 23.8 2.9 25.4 5.2 L9.8 6 Z", wide: 1.1, long: 1.08 },
  cybertruck: { side: "M1.5 10 L1.5 7.6 L12.5 1.6 L30 6.4 L30.5 10 " + wheels, glass: "M8 5.2 L12.6 2.7 L22 5.3 L21.6 6.2 L7.6 6.4 Z", wide: 1.12, long: 1.12, square: true },
};
// Which drawing a model label such as "Model Y Long Range" gets.
function carShape(model) {
  const m = (model || "").toLowerCase().replace(/[^a-z0-9]/g, "");
  return CARS[["cybertruck", "models", "modelx", "modely", "model3"].find((k) => m.startsWith(k))] || CARS.model3;
}
function drawCar(model) {
  const c = carShape(model), glass = mix(T.bg, "#000000", T.light ? 0.75 : 0.2), trim = mix(T.text, T.bg, T.light ? 0.6 : 0.1);
  $("car-icon").innerHTML = `<path d="${c.side}" style="fill: var(--car, #2a6ff0)"/><path d="${c.glass}" fill="${glass}"/><circle cx="8" cy="10.6" r="2" fill="${glass}" stroke="${trim}" stroke-width="0.9"/><circle cx="25" cy="10.6" r="2" fill="${glass}" stroke="${trim}" stroke-width="0.9"/>`;
  car.getElement().innerHTML = `<g transform="scale(${1.15 * c.wide} ${1.15 * c.long})"><rect x="-7" y="-14" width="14" height="28" rx="${c.square ? 1.5 : 5}" style="fill: var(--car, #2a6ff0)" stroke="${trim}" stroke-width="1"/><rect x="-5" y="-7" width="10" height="11" rx="${c.square ? 0.8 : 2}" fill="${glass}"/><rect x="-5" y="10.5" width="10" height="1.5" fill="#e0342b"/></g>`;
}

// The page is titled with the car's own name and model. Both are kept on the
// device so the next visit shows them at once.
function identify(name, model, color) {
  if (name) localStorage.setItem("car.name", name);
  if (model) localStorage.setItem("car.model", model);
  name = name || localStorage.getItem("car.name");
  model = model || localStorage.getItem("car.model");
  if (name) $("site-name").textContent = document.title = name;
  $("model").textContent = (model || "").toUpperCase();
  $("model-box").hidden = !model;
  drawCar(model);
  if (/^#[0-9a-f]{6}$/i.test(color || "")) localStorage.setItem("car.color", color);
  color = localStorage.getItem("car.color");
  if (color) document.documentElement.style.setProperty("--car", color);
}
identify();

// --- panel width ------------------------------------------------------------

// The side panel can be dragged wider, and the width is kept on the device.
{
  const grip = $("grip"), root = document.documentElement;
  const set = (w, keep) => {
    w = Math.round(Math.max(320, Math.min(w, 760, innerWidth - 420)));
    root.style.setProperty("--side", w + "px");
    if (keep) localStorage.setItem("side.width", w);
  };
  const reset = () => { root.style.removeProperty("--side"); localStorage.removeItem("side.width"); };
  const kept = +localStorage.getItem("side.width");
  if (kept) set(kept);
  grip.addEventListener("pointerdown", (e) => {
    e.preventDefault();
    grip.setPointerCapture(e.pointerId);
    grip.classList.add("dragging");
    const left = $("side").getBoundingClientRect().left;
    const move = (ev) => set(ev.clientX - left);
    const done = (ev) => {
      set(ev.clientX - left, true);
      grip.classList.remove("dragging");
      grip.removeEventListener("pointermove", move);
    };
    grip.addEventListener("pointermove", move);
    grip.addEventListener("pointerup", done, { once: true });
    grip.addEventListener("pointercancel", () => { grip.classList.remove("dragging"); grip.removeEventListener("pointermove", move); }, { once: true });
  });
  grip.addEventListener("dblclick", reset);
  grip.addEventListener("keydown", (e) => {
    const step = { ArrowLeft: -16, ArrowRight: 16 }[e.key];
    if (step) set($("side").getBoundingClientRect().width + step, true);
    if (e.key === "Home") reset();
  });
}

// What a kWh costs at a saved place; empty goes back to the everyday price.
$("place-price").addEventListener("change", async () => {
  const p = state.place, v = $("place-price").value;
  if (!p || !p.id) return;
  try {
    await getJSON("api/places/" + p.id + "/price", { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ price: v === "" ? null : +v }) });
    $("send-status").className = "mono dim";
    $("send-status").textContent = v === "" ? "Charging here uses the everyday price" : "Charging here costs " + money(+v) + " a kWh";
    places = await getJSON("api/places");
  } catch (err) {
    $("send-status").className = "mono bad";
    $("send-status").textContent = "Could not save the price";
  }
});

// A heading and a row for the lists on the Insights tab.
function heading(text) { const h = el(`<div class="section mono dim"></div>`); h.textContent = text; return h; }
function plainRow(main, ...notes) {
  const row = el(`<div class="stop"><span class="stop-main"><span class="stop-name"></span></span></div>`);
  row.querySelector(".stop-name").textContent = main;
  for (const n of notes.filter(Boolean)) { const s = el(`<span class="mono dim"></span>`); s.textContent = n; row.firstChild.append(s); }
  return row;
}

// What the history says about the car: the battery's size over time, energy
// use by weather and speed, how it spent the week, what sentry saw.
async function renderInsights() {
  const list = $("list");
  $("count").textContent = "Insights";
  $("totals").textContent = "Loading";
  let d;
  try { d = await getJSON("api/insights"); } catch (err) { $("totals").textContent = "Could not load"; return; }
  if (state.tab !== "insights") return;
  $("totals").textContent = "From everything recorded";
  const out = [];

  out.push(heading("Battery health"));
  const days = d.health.filter((h) => h.range != null || h.capacity != null);
  if (days.length) {
    const first = days[0], last = days[days.length - 1], grid = el(`<div class="stats"></div>`);
    const change = (k) => (first[k] && last[k] && days.length > 1 ? (last[k] >= first[k] ? "+" : "") + ((last[k] / first[k] - 1) * 100).toFixed(1) + "% since " + fmtShort.format(new Date(first.day + "T12:00")) : "");
    if (last.range != null) grid.append(stat("Full charge", far(last.range), change("range")));
    if (last.capacity != null) grid.append(stat("Pack holds", kwh(last.capacity), change("capacity")));
    const pts = days.filter((h) => h.range != null);
    if (pts.length > 2) {
      const lo = Math.min(...pts.map((p) => p.range)), hi = Math.max(...pts.map((p) => p.range)), span = Math.max(hi - lo, 1);
      const line = pts.map((p, i) => (i / (pts.length - 1) * 300).toFixed(1) + "," + (34 - (p.range - lo) / span * 32).toFixed(1)).join(" ");
      const g = el(`<div class="stat wide"><span class="mono dim">Full charge, day by day</span><svg class="spark" viewBox="0 0 300 36" preserveAspectRatio="none" role="img"><polyline fill="none" stroke="${T.accent}" stroke-width="1.5" vector-effect="non-scaling-stroke" points="${line}"/></svg><span class="dim"></span></div>`);
      g.querySelector("svg").setAttribute("aria-label", "Range at a full charge from " + far(pts[0].range) + " to " + far(last.range));
      g.lastChild.textContent = far(lo) + " to " + far(hi);
      grid.append(g);
    }
    out.push(grid);
    if (days.length < 14) out.push(el(`<p class="empty">An estimate from the range and energy the car reports. It steadies after a few weeks of readings.</p>`));
  } else out.push(el(`<p class="empty">Shows once the car has reported its range above a half charge.</p>`));

  const bars = (title, rows, label) => {
    if (!rows.length) return;
    out.push(heading(title));
    const top = Math.max(...rows.map((r) => r.kWh / r.miles));
    const box = el(`<div class="bars"></div>`);
    for (const r of rows) {
      const row = el(`<div class="bar"><span></span><span class="track"><i></i></span><b></b><span class="mono dim"></span></div>`);
      row.children[0].textContent = label(r.from);
      row.querySelector("i").style.width = (r.kWh / r.miles / top * 100).toFixed(1) + "%";
      row.children[2].textContent = perDistance(r.kWh, r.miles * 1609.344);
      row.children[3].textContent = miles(r.miles * 1609.344);
      box.append(row);
    }
    out.push(box);
  };
  bars("Energy use by temperature outside", d.byTemp, (c) => fahrenheit(c).replace(/°.$/, "") + "–" + fahrenheit(c + 5));
  bars("Energy use by average speed", d.bySpeed, (mph) => fast(mph).split(" ")[0] + "–" + fast(mph + 10));
  if (!d.byTemp.length && !d.bySpeed.length) out.push(heading("Energy use"), el(`<p class="empty">Shows after a few drives of two miles or more.</p>`));

  out.push(heading("The last seven days"));
  const total = d.states.reduce((s, x) => s + (new Date(x.to) - new Date(x.from)), 0);
  if (total) {
    const strip = el(`<div class="strip" role="img"></div>`), hours = {};
    for (const s of d.states) {
      const ms = new Date(s.to) - new Date(s.from), seg = el(`<i></i>`);
      hours[s.state] = (hours[s.state] || 0) + ms / 3600000;
      seg.className = s.state;
      seg.style.flexGrow = ms;
      seg.title = s.state + " " + dayLabel(new Date(s.from)) + " " + fmtTime.format(new Date(s.from)) + " – " + fmtTime.format(new Date(s.to));
      strip.append(seg);
    }
    const names = { driving: "Driving", charging: "Charging", awake: "Awake", asleep: "Asleep" }, legend = el(`<div class="legend mono"></div>`);
    for (const [k, name] of Object.entries(names)) {
      if (!hours[k]) continue;
      const item = el(`<span><i></i><span></span></span>`);
      item.firstChild.className = k;
      item.lastChild.textContent = name + " " + (hours[k] < 10 ? hours[k].toFixed(1) : Math.round(hours[k])) + " h";
      legend.append(item);
    }
    strip.setAttribute("aria-label", legend.textContent);
    out.push(strip, legend, el(`<p class="empty">Asleep is a guess: the car is taken to be asleep when it reports nothing for 20 minutes.</p>`));
  } else out.push(el(`<p class="empty">Nothing recorded yet.</p>`));

  out.push(heading("Sentry events"));
  for (const e of d.sentry) {
    const at = new Date(e.at), row = plainRow(e.kind === "alarm" ? "Alarm went off" : "Noticed something nearby", dayLabel(at) + " " + fmtTime.format(at) + (e.place ? " · " + e.place : ""));
    if (e.lat) { row.classList.add("link"); row.tabIndex = 0; row.addEventListener("click", () => openPlace({ name: e.place || "", address: "", lat: e.lat, lon: e.lon, saved: false })); }
    out.push(row);
  }
  if (!d.sentry.length) out.push(el(`<p class="empty">Nothing seen. Whatever Sentry notices is listed here from now on.</p>`));

  out.push(heading("Software versions"));
  for (const v of d.versions) out.push(plainRow(v.version, "since " + dayLabel(new Date(v.since))));
  if (!d.versions.length) out.push(el(`<p class="empty">The car has not reported its version yet.</p>`));
  list.replaceChildren(...out);
}

// Settings, and the same pages one at a time for a new installation.
async function openSettings(wizard) {
  const dlg = $("settings"), body = $("settings-body"), put = (url, v) => getJSON(url, { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify(v) });
  const [setup, switches] = await Promise.all([getJSON("api/setup").catch(() => ({})), getJSON("api/settings").catch(() => ({}))]);
  const prefs = { ...(state.prefs || {}) }, can = state.can || {};
  // A change that redraws the page is applied when the dialog closes.
  let dirty = false;
  const pages = [];
  const page = (title, ...nodes) => { const box = el(`<section></section>`); box.append(heading(title), ...nodes.filter(Boolean)); pages.push(box); return box; };
  const line = (label, value, good) => {
    const row = el(`<div class="pick"><span></span><span class="mono"></span></div>`);
    row.firstChild.textContent = label;
    row.lastChild.textContent = value;
    row.lastChild.className = "mono " + (good ? "ok" : "dim");
    return row;
  };

  const heard = setup.lastReading ? new Date(setup.lastReading) : null;
  page("Connections",
    line("Readings from the car", heard ? "last " + dayLabel(heard) + " " + fmtTime.format(heard) : "nothing yet", !!heard),
    line("Controls", can.sender ? [can.nav && "navigation", can.commands && "commands", can.charging && "charging"].filter(Boolean).join(", ") || "none allowed" : "read-only", !!can.sender),
    line("Addresses and search", setup.geocoder ? "connected" : "not set up", setup.geocoder),
    line("Businesses", setup.businesses ? "loaded" : "not loaded", setup.businesses),
    line("Routes", setup.router ? "connected" : "not set up", setup.router),
    line("Notifications", setup.alerts ? "connected" : "not set up", setup.alerts),
    el(`<p class="empty">Each of these is switched on where the site is installed. The README lists the setting for each one.</p>`));

  if (wizard && !setup.home) {
    const find = el(`<div><p class="empty">Trips are counted from home to home. Search for your address, or skip this and hold a spot on the map later.</p><form class="name-form"><label class="sr" for="home-find">Home address</label><input id="home-find" placeholder="Home address" autocomplete="street-address"><button>Search</button></form><div class="list"></div><p class="mono dim" role="status"></p></div>`);
    const [, form, hits, said] = find.children;
    form.addEventListener("submit", async (ev) => {
      ev.preventDefault();
      said.textContent = "Searching";
      let found = [];
      try { found = await getJSON("api/search?" + new URLSearchParams({ q: form.querySelector("input").value })); } catch (err) { /* Shown as no results. */ }
      said.textContent = found.length ? "" : setup.geocoder ? "No address found" : "Address search is not set up";
      hits.replaceChildren(...found.slice(0, 5).map((h) => {
        const b = el(`<button class="stop"><span class="stop-main"><span class="stop-name"></span><span class="mono dim"></span></span></button>`);
        b.querySelector(".stop-name").textContent = h.name;
        b.querySelector(".mono").textContent = h.detail || "";
        b.addEventListener("click", async () => {
          try {
            await getJSON("api/places", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ name: "Home", lat: h.lat, lon: h.lon, alert: false, home: true }) });
            hits.replaceChildren();
            said.textContent = "Home is " + h.name;
            dirty = true;
          } catch (err) { said.textContent = "Could not save"; }
        });
        return b;
      }));
    });
    page("Home", find);
  }

  const choose = (label, key, options) => {
    const row = el(`<div class="pick"><label></label><select></select></div>`), id = "set-" + key;
    row.firstChild.textContent = label;
    row.firstChild.htmlFor = row.lastChild.id = id;
    for (const [value, name] of options) row.lastChild.append(new Option(name, value, false, (prefs[key] || options[0][0]) === value));
    row.lastChild.addEventListener("change", () => put("api/prefs", { [key]: row.lastChild.value }).then(() => { dirty = true; }).catch(() => {}));
    return row;
  };
  const amount = (label, key, hint, attrs) => {
    const row = el(`<div class="pick"><label></label><input></div>`), id = "set-" + key;
    row.firstChild.textContent = label;
    row.firstChild.htmlFor = row.lastChild.id = id;
    Object.assign(row.lastChild, attrs, { placeholder: hint, value: prefs[key] || "" });
    row.lastChild.addEventListener("change", () => put("api/prefs", { [key]: row.lastChild.value.trim() }).then(() => { dirty = true; row.lastChild.setCustomValidity(""); }).catch(() => { row.lastChild.setCustomValidity("Not a valid value"); row.lastChild.reportValidity(); }));
    return row;
  };
  page("Units and prices",
    choose("Distance", "distance", [["mi", "Miles"], ["km", "Kilometers"]]),
    choose("Temperature", "temperature", [["F", "Fahrenheit"], ["C", "Celsius"]]),
    choose("Tire pressure", "pressure", [["psi", "psi"], ["bar", "bar"], ["kPa", "kPa"]]),
    amount("Currency symbol", "currency", "$", { maxLength: 4, size: 5 }),
    amount("Price of a kWh", "price", "0.12", { type: "number", min: 0, step: 0.01 }),
    amount("Price at fast chargers", "priceFast", "same", { type: "number", min: 0, step: 0.01 }),
    el(`<p class="empty">Charging sessions are costed at these prices. A saved place can have its own price, set on the place's page.</p>`));

  const KEYS = [["bg", "Background"], ["panel", "Panels"], ["row", "Rows"], ["line", "Borders"], ["text", "Text"], ["dim", "Quiet text"], ["accent", "Accent"], ["live", "Live"], ["ink", "Text on accent"], ["warn", "Cautions"]];
  let picked = localStorage.getItem("theme") || themeName;
  const swatches = el(`<div class="themes" role="radiogroup" aria-label="Theme"></div>`), colors = el(`<div class="colors"></div>`), themeSaid = el(`<p class="mono dim" role="status"></p>`);
  const custom = () => Object.fromEntries(KEYS.map(([k]) => [k, colors.querySelector(`[data-key="${k}"]`).value]));
  const drawSwatches = () => swatches.replaceChildren(...Object.entries(THEMES).map(([key, t]) => {
    const b = el(`<button class="swatch" role="radio"></button>`);
    b.title = t.name;
    b.setAttribute("aria-label", t.name + " theme");
    b.setAttribute("aria-checked", key === picked);
    b.style.background = `linear-gradient(135deg, ${t.bg} 50%, ${t.accent} 50%)`;
    b.addEventListener("click", () => {
      picked = key;
      localStorage.setItem("theme", key);
      paint(t);
      for (const [k] of KEYS) colors.querySelector(`[data-key="${k}"]`).value = t[k];
      dirty = true;
      drawSwatches();
    });
    return b;
  }));
  for (const [k, label] of KEYS) {
    const cell = el(`<label><input type="color"><span></span></label>`);
    cell.firstChild.dataset.key = k;
    cell.firstChild.value = T[k];
    cell.lastChild.textContent = label;
    cell.firstChild.addEventListener("input", () => { const c = custom(); paint({ ...c, light: luminance(c.bg) > 0.5 }); });
    colors.append(cell);
  }
  drawSwatches();
  const keep = el(`<button class="chip primary">Save as my theme</button>`), everywhere = el(`<button class="chip">Use on every device</button>`);
  keep.addEventListener("click", async () => {
    const c = custom(), text = JSON.stringify(c);
    try { await put("api/prefs", { themeCustom: text }); } catch (err) { themeSaid.textContent = "Could not save"; return; }
    THEMES.custom = { ...c, name: "Custom", light: luminance(c.bg) > 0.5 };
    localStorage.setItem("theme.custom", text);
    localStorage.setItem("theme", picked = "custom");
    dirty = true;
    drawSwatches();
    themeSaid.textContent = "Saved. The map takes the new colors when this closes.";
  });
  everywhere.addEventListener("click", () => put("api/prefs", { theme: picked }).then(() => { themeSaid.textContent = THEMES[picked].name + " is the theme for devices that have not picked their own"; }).catch(() => { themeSaid.textContent = "Could not save"; }));
  const tune = el(`<details class="more"><summary class="mono dim">Customize the colors</summary></details>`), keepRow = el(`<div class="plan-actions"></div>`), everyRow = el(`<div class="plan-actions"></div>`);
  keepRow.append(keep);
  everyRow.append(everywhere);
  tune.append(colors, keepRow);
  page("Theme", swatches, tune, everyRow, themeSaid);

  const names = { alertSentry: "The alarm goes off", alertUnlocked: "Left unlocked away from home", alertUnplugged: "At home in the evening, not plugged in", alertUpdate: "A software update is ready", alertLowTire: "A tire is low" };
  page("Notify me when", ...Object.entries(names).map(([key, label]) => {
    const row = el(`<div class="pick"><span></span><button class="switch" role="switch"></button></div>`);
    row.firstChild.textContent = label;
    row.lastChild.setAttribute("aria-label", label);
    row.lastChild.setAttribute("aria-checked", !!switches[key]);
    row.lastChild.addEventListener("click", () => put("api/settings", { [key]: row.lastChild.getAttribute("aria-checked") !== "true" }).then((s) => row.lastChild.setAttribute("aria-checked", !!s[key])).catch(() => {}));
    return row;
  }), el(`<p class="empty"></p>`)).lastChild.textContent = setup.alerts ? "Arrivals and departures are switched on per place, from the place's page." : "Notifications are not connected yet: nothing is sent until the site is given a webhook to call.";

  const data = el(`<div><div class="plan-actions"><a class="chip export" href="api/backup" download>Download everything</a><label class="chip export">Bring in a file<input type="file" class="sr" accept=".gz,.ndjson,.csv"></label></div><p class="mono dim" role="status"></p><p class="empty">The download holds every reading, place and setting, and goes back in here. A CSV export from TeslaFi, or of TeslaMate's positions table, can be brought in as well.</p></div>`);
  data.querySelector("input").addEventListener("change", async (ev) => {
    const file = ev.target.files[0], said = data.querySelector("p");
    if (!file) return;
    said.textContent = "Bringing in " + file.name;
    try {
      const res = await call("api/backup", { method: "POST", body: file });
      const text = await res.text();
      said.textContent = res.ok ? text : "Could not bring it in: " + text;
      dirty = dirty || res.ok;
    } catch (err) { said.textContent = "Could not bring it in"; }
    ev.target.value = "";
  });
  if (!SHARED) page("Your data", data);

  let at = 0;
  const show = () => {
    pages.forEach((p, i) => { p.hidden = wizard && i !== at; });
    $("settings-steps").hidden = !wizard;
    $("settings-step").textContent = (at + 1) + " of " + pages.length;
    $("settings-back").disabled = at === 0;
    $("settings-next").textContent = at === pages.length - 1 ? "Done" : "Next";
    body.scrollTop = 0;
  };
  $("settings-title").textContent = wizard ? "Welcome" : "Settings";
  $("settings-back").onclick = () => { at = Math.max(0, at - 1); show(); };
  $("settings-next").onclick = () => { if (at === pages.length - 1) dlg.close(); else { at++; show(); } };
  $("settings-close").onclick = () => dlg.close();
  dlg.onclose = async () => {
    // Closing the walk-through any way counts as having seen it.
    if (wizard) await put("api/prefs", { setup: "done" }).catch(() => {});
    if (dirty) location.reload();
  };
  body.replaceChildren(...pages);
  show();
  dlg.showModal();
}
$("open-settings").addEventListener("click", () => openSettings(false));
