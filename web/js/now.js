import { $, CAR, SHARED, getJSON, reducedMotion, startOfDay, state } from "./core.js";
import { title } from "./drives.js";
import { load } from "./feed.js";
import { t } from "./lang.js";
import { car, placeCar, showNow } from "./map.js";
import { drawPlan } from "./plan.js";
import { closePlayer } from "./playback.js";
import { openSettings } from "./settings.js";
import { T, mix, siteTheme } from "./theme.js";
import { date, dots, duration, percent, roadMiles, sitePrefs, time } from "./units.js";
import { refreshVitals } from "./vitals.js";

// --- the car, now -----------------------------------------------------------

export async function refreshNow() {
  let now;
  try { now = await getJSON("api/now"); } catch (err) { return; }
  if (state.tab === "plan" && !$("feed-view").hidden) getJSON("api/plan").then((p) => {
    if (!state.saving && JSON.stringify(p) !== JSON.stringify(state.plan) && state.tab === "plan") { state.plan = p; drawPlan(); }
  }).catch(() => {});
  // The server names the car's own shortcuts in English.
  if (now.suggest) now.name = now.suggest === "Work" ? t("place.work") : t("place.favorite");
  const moved = !state.now || state.now.at !== now.at;
  const first = !state.now;
  state.now = now;
  if (now.car && now.car !== carName) { carName = now.car; rename(document.body); }
  identify(now.car, now.model, now.color);
  // Controls the login does not allow are left off the page.
  state.can = now.can || {};
  for (const name of ["sender", "nav", "commands", "charging"]) document.body.classList.toggle("no-" + name, !state.can[name]);
  const prefs = now.prefs || {};
  sitePrefs(prefs);
  siteTheme(prefs.theme || now.theme, now.accent);
  offerCars(now.cars || []);
  // A new installation is walked through its settings once.
  if (!SHARED && !prefs.setup && !state.asked) { state.asked = true; openSettings(true); }
  if (!now.at) {
    $("now-title").textContent = t("now.noPosition");
    $("now-sub").textContent = t("now.waiting");
    return;
  }
  const { charge, driving } = now, since = now.since ? new Date(now.since) : null;
  $("now-dot").className = "dot " + (driving ? "driving" : charge ? "charging" : "parked");
  $("now-title").textContent = driving ? (now.heading ? t("now.drivingTo", { place: now.heading }) : t("now.driving")) : charge ? t("now.chargingAt", { place: title(now) }) : t("now.parkedAt", { place: title(now) });
  // A change in charging shows in the overlay cards at once.
  if (!!charge !== state.wasCharging) { state.wasCharging = !!charge; refreshVitals(); }
  const rest = !since ? "" : driving && now.minutes != null ? t("feed.toGo", { left: (now.miles != null ? roadMiles(now.miles) + ", " : "") + duration(now.minutes * 60) }) : duration((Date.now() - since) / 1000);
  $("now-sub").textContent = since ? t("now.since", { when: (startOfDay(since) < startOfDay(new Date()) ? date(since) + " " : "") + time(since) }) + " · " + rest : "";
  const extra = driving ? dots(now.arrive != null && t("now.arriveWith", { battery: percent(now.arrive) }), now.delay >= 1 && t("now.delay", { duration: duration(now.delay * 60) }))
    : charge ? dots(charge.battery != null && percent(charge.battery) + (charge.limit != null ? " → " + percent(charge.limit) : ""), charge.power && Math.round(charge.power) + " kW", charge.hoursLeft && t("common.left", { duration: duration(charge.hoursLeft * 3600) })) : "";
  $("now-extra").hidden = !extra;
  $("now-extra").textContent = extra;
  // The car has this spot saved, but not under a name it shares.
  $("name-here").hidden = !now.suggest;
  $("name-here").textContent = now.suggest === "Work" ? t("now.nameWork") : t("now.nameFavorite");
  if (!$("player").hidden) return;
  placeCar();
  if (first) showNow(0);
  // A moving car adds to today's drive, so the feed is refreshed with it.
  if (moved && !first && now.driving && (state.range === "recent" || +state.anchor === +startOfDay(new Date()))) load(true, true);
}

// More than one car: a chooser beside the name. A change starts the page
// again as the other car.
function offerCars(cars) {
  const pick = $("car-pick");
  if (cars.length < 2 || pick.options.length) return;
  pick.append(...cars.map((c, i) => new Option(c.name || c.model || t("cars.numbered", { n: i + 1 }), i, false, String(i) === (CAR || "0"))));
  pick.hidden = false;
  pick.addEventListener("change", () => {
    localStorage.setItem("car", pick.value);
    for (const k of ["car.name", "car.model", "car.color"]) localStorage.removeItem(k);
    location.reload();
  });
}

$("now").addEventListener("click", () => {
  if (!state.now || !state.now.at) return;
  closePlayer();
  showNow(reducedMotion ? 0 : 900);
});

// --- the car's name ---------------------------------------------------------

// Wherever the page says "the car", it says the car's own name once the car
// has reported one. Done on the finished page so every message, present and
// future, is covered, the server's replies included.
let carName = "";
const HAS_CAR = new RegExp(t("car.pattern")), THE_CAR = new RegExp(HAS_CAR, "g");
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
