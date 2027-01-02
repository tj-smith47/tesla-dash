// Every address the page uses is relative to where it was opened, so the
// same page works at the site's root and under a share link.
export const BASE = new URL(".", location.href).href;
// A share link shows one fixed set of drives and nothing else.
export const SHARED = location.pathname.startsWith("/s/");
document.body.classList.toggle("shared", SHARED);

export const $ = (id) => document.getElementById(id);
export const reducedMotion = matchMedia("(prefers-reduced-motion: reduce)").matches;
export const phone = matchMedia("(max-width: 760px)");

export const RECENT_DAYS = 14;
export const NEAR_METERS = 150;

export function startOfDay(d) { return new Date(d.getFullYear(), d.getMonth(), d.getDate()); }
export function addDays(d, n) { return new Date(d.getFullYear(), d.getMonth(), d.getDate() + n); }
export function sum(list, value) { return list.reduce((s, x) => s + value(x), 0); }
export function groupBy(list, key) {
  const groups = new Map();
  for (const x of list) groups.set(key(x), [...(groups.get(key(x)) || []), x]);
  return groups;
}

export const state = {
  range: "recent",
  anchor: startOfDay(new Date()),
  tab: "activity",
  drives: [],     // every drive in the shown range, oldest first
  charges: [],    // charging sessions in the shown range
  places: [],     // the saved places
  drivers: [],    // who drives, the default first
  car: null,      // the car's latest readings
  plan: [],       // the planned trip's stops, in order
  saving: 0,      // changes to the plan on their way to the server
  picking: false, // the next click on the map adds a stop there
  // Which overlays are drawn; the owner's choice is kept between visits.
  chargers: !SHARED && localStorage.getItem("layer.chargers") !== "off",
  sentry: !SHARED && localStorage.getItem("layer.sentry") !== "off",
  vehicle: localStorage.getItem("layer.vehicle") !== "off",
  // Off until asked for: the map stays clean by default.
  businesses: !SHARED && localStorage.getItem("layer.businesses") === "on",
  playing: false,
  playSet: [],    // the drives the player runs over
  reach: {},      // how far each long list has been drawn, by its name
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

// Imports run one way, from the views down to the map and this file. A module
// that has to reach a view above it calls it through here; main.js fills it.
export const page = {};

// Marks one of the tabs or ranges as the chosen one. kind is "tab" or "range".
export function choose(kind, value) {
  state[kind] = value;
  document.querySelectorAll(`.${kind}s [data-${kind}]`).forEach((b) => b.setAttribute("aria-pressed", b.dataset[kind] === value));
}

// The first and last moment of the chosen range.
export function bounds() {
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

// With several cars on one site, every request names the one this device is
// looking at, by its number in the list the site gives.
export const CAR = localStorage.getItem("car") || "";
export function call(url, options = {}) {
  return fetch(url, CAR ? { ...options, headers: { ...(options.headers || {}), "X-Car": CAR } } : options);
}
// Like call, but a refusal is thrown with the server's own words.
export async function ask(url, options) {
  const res = await call(url, options);
  if (!res.ok) throw new Error((await res.text()).trim() || res.status);
  return res;
}
export async function getJSON(url, options) {
  const res = await ask(url, options);
  return res.status === 204 ? null : res.json();
}
// The options of a request that carries a JSON body.
export function json(method, body) {
  return { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) };
}
// A failure in few enough words for a status line.
export function reason(err, most = 120) { return String(err.message || err).slice(0, most); }
