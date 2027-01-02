import { $, ask, getJSON, json, page, reducedMotion, state } from "./core.js";
import { efficiency, seconds, shown, title } from "./drives.js";
import { t } from "./lang.js";
import { bearing, car, drawLine, drawRoutes, fit, flag, map, placeCar } from "./map.js";
import { T } from "./theme.js";
import { el, pick, say, segments, sparkline, statusLine } from "./ui.js";
import { dayLabel, duration, fast, kwh, miles, percent, temperature, time } from "./units.js";

// One pass through any selection takes this long at 1×, whether it is a
// single errand or a month.
const PLAY_SECONDS = 30;
const SPEEDS = [1, 2, 4, 0.5];

function markLegs() {
  document.querySelectorAll(".leg").forEach((leg) => leg.setAttribute("aria-current", leg.drive === state.sel));
}
export function selectDrive(d) {
  state.sel = d;
  markLegs();
  openPlayer([d]);
}
export function playDrives(drives) {
  state.sel = null;
  markLegs();
  openPlayer(drives);
  play();
}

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
  if (state.place) page.closePlace();
  flag.remove();
  drawLine("ahead", null);
  pause();
  state.playSet = drives;
  index();
  $("player").hidden = false;
  document.body.classList.add("playing-open");
  drawRoutes(drives);
  const only = drives.length === 1 ? drives[0] : null;
  showDriveStats(only);
  showGraphs(only);
  // More marks than this run together into one bar, and every frame of the
  // playback goes over all of them.
  $("ticks").replaceChildren(...(drives.length > 200 ? [] : drives).map((d) => {
    const s = el(`<span></span>`);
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
  for (const [field, label, format, color] of [["VehicleSpeed", t("drive.speed"), fast, T.accent], ["BatteryLevel", t("readings.battery"), percent, T.live]]) {
    const pts = series[field] || [];
    if (pts.length < 2) continue;
    const top = Math.max(...pts.map((p) => p[1]), 1), most = t("drive.upTo", { most: format(top) });
    box.append(el(`<div class="graph"></div>`, el(`<span class="mono dim"></span>`, label + " · " + most), sparkline(pts.map(([at, v]) => [(at - t0) / span, v / top]), color, t("drive.graph", { label, most }))));
  }
  if (box.children.length) $("drive-stats").after(box);
}

// Who drove, changed by a tap on another name.
function showDriver(d) {
  const box = $("driver-pick");
  box.hidden = !d || state.drivers.length < 2;
  if (box.hidden) return;
  const status = statusLine(), title = t("driver.title");
  // A name since taken off the list stays on its drives.
  const names = [...new Set([...state.drivers, d.driver])].filter(Boolean);
  box.replaceChildren(pick(title, segments(names.map((name) => [name, name]), d.driver, async (driver) => {
    if (driver === d.driver) return false;
    try {
      await ask("api/driver", json("POST", { start: d.start, driver }));
    } catch (err) {
      say(status, t("common.saveFailed"), true);
      return false;
    }
    d.driver = driver;
    say(status, t("common.saved"));
    if (state.tab === "activity" || state.tab === "totals") { page.render(); markLegs(); }
    return true;
  }, title)), status);
}

// The figures for one drive, shown under the timeline.
function showDriveStats(d) {
  const box = $("drive-stats");
  box.hidden = $("label-form").hidden = !d;
  showDriver(d);
  if (!d) return;
  $("label").value = d.label || "";
  $("label-status").textContent = "";
  $("labels").replaceChildren(...[...new Set(state.drives.map((x) => x.label).filter(Boolean))].map((l) => Object.assign(el(`<option></option>`), { value: l })));
  const hours = seconds(d) / 3600;
  const items = [
    [t("drive.distance"), miles(d.meters)],
    [t("drive.time"), duration(seconds(d))],
    [t("drive.average"), hours ? fast(d.meters / 1609.344 / hours) : ""],
    [t("drive.topSpeed"), d.maxSpeed != null ? fast(d.maxSpeed) : ""],
    [t("drive.energy"), d.energyUsed ? kwh(d.energyUsed) : ""],
    [t("drive.efficiency"), efficiency([d])],
    [t("readings.battery"), d.batteryStart != null && d.batteryEnd != null ? percent(d.batteryStart) + " → " + percent(d.batteryEnd) : ""],
    [t("readings.outside"), d.outsideTemp != null ? temperature(d.outsideTemp) : ""],
    [t("drive.selfDriven"), d.selfDrivenMeters ? percent((d.selfDrivenMeters / d.meters) * 100) : ""],
  ].filter(([, v]) => v);
  box.replaceChildren(...items.map(([label, value]) => el(`<span></span>`, el(`<span class="mono dim"></span>`, label), el(`<span></span>`, value))));
}

$("label-form").addEventListener("submit", (e) => { e.preventDefault(); $("label").blur(); });
$("label").addEventListener("change", async () => {
  const d = state.playSet[0], label = $("label").value.trim();
  try {
    await ask("api/labels", json("POST", { start: d.start, label }));
  } catch (err) {
    $("label-status").textContent = t("common.saveFailed");
    return;
  }
  d.label = label;
  $("label-status").textContent = label ? t("common.saved") : t("label.removed");
  if (state.tab === "activity") { page.render(); markLegs(); }
});

export function closePlayer() {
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
$("play-all").addEventListener("click", () => playDrives(state.drives));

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
    bearing: from === to || from.drive !== to.drive ? null : bearing(from, to, a.lat),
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
  $("now-time").textContent = dayLabel(when) + " · " + time(when);
  $("now-label").textContent = (arrived ? t("player.arrived") : t("player.drivingTo")) + " · " + title(d.to);
  $("scrub").setAttribute("aria-valuetext", $("now-time").textContent + ", " + $("now-label").textContent);

  if (at.bearing !== null) lastBearing = at.bearing;
  car.setLngLat([at.lon, at.lat]).setRotation(lastBearing).addTo(map);

  // The travelled part of the current drive is drawn brighter. Earlier
  // drives keep their own colours so a month of driving does not turn into
  // one white knot.
  const done = [];
  for (let k = at.i; k >= 0 && path[k].drive === at.drive; k--) done.unshift([path[k].lon, path[k].lat]);
  done.push([at.lon, at.lat]);
  drawLine("done", state.pos > 0 && done.length > 1 ? done : null);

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
  $("play").setAttribute("aria-label", t("player.pause"));
  lastTick = performance.now();
  // The camera move above must finish before following starts, or the two
  // fight over the centre.
  setTimeout(() => { lastTick = performance.now(); frame = requestAnimationFrame(tick); }, reducedMotion ? 0 : 620);
}

function pause() {
  state.playing = false;
  cancelAnimationFrame(frame);
  $("play-icon").innerHTML = PLAY_ICON;
  $("play").setAttribute("aria-label", t("common.play"));
}
export function togglePlay() { if (state.playing) pause(); else play(); }

$("play").addEventListener("click", togglePlay);
$("scrub").addEventListener("input", (e) => seek((e.target.value / 1000) * state.total));
function setSpeed(speed) {
  state.speed = speed;
  $("speed").textContent = (state.speed === 0.5 ? "½" : state.speed) + "×";
  $("speed").setAttribute("aria-label", t("player.speed", { speed: state.speed }));
}
setSpeed(1);
$("speed").addEventListener("click", () => setSpeed(SPEEDS[(SPEEDS.indexOf(state.speed) + 1) % SPEEDS.length]));
// Dragging the map during playback is the user taking the camera back.
map.on("dragstart", () => { state.follow = false; });
