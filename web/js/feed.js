import { $, SHARED, RECENT_DAYS, addDays, bounds, choose, getJSON, state, sum } from "./core.js";
import { renderCar } from "./car.js";
import { renderCharges } from "./charging.js";
import { estimated, isHome, meters, seconds, selfShare, shown, title, tripsOf } from "./drives.js";
import { renderInsights } from "./insights.js";
import { drawRoutes, fit, placeCar, ready } from "./map.js";
import { openPlace } from "./place.js";
import { renderPlan } from "./plan.js";
import { closePlayer, playDrives, selectDrive } from "./playback.js";
import { renderTotals } from "./totals.js";
import { chip, el, empty, marker, spotRow } from "./ui.js";
import { dayLabel, dots, duration, miles, percent, plural, rangeLabel, roadMiles, time } from "./units.js";

let request = 0;
export async function load(quiet) {
  const mine = ++request;
  const [from, to] = bounds();
  $("datelabel").textContent = rangeLabel();
  $("datenav").hidden = state.range === "recent" || state.range === "custom";
  $("custom").hidden = state.range !== "custom";
  const range = new URLSearchParams({ from: from.toISOString(), to: to.toISOString() });
  let drives, sessions = [];
  try {
    // The charging log is extra: the drives still show if it fails.
    if (SHARED) drives = await getJSON("api/drives");
    else [drives, sessions] = await Promise.all([getJSON("api/drives?" + range), getJSON("api/charges?" + range).catch(() => [])]);
  } catch (err) {
    if (mine === request && !quiet) {
      $("count").textContent = "Could not load";
      if (SHARED) return;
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

export function render() {
  $("feed-view").dataset.tab = state.tab;
  $("play-all").hidden = true;
  $("list").replaceChildren();
  $("self-line").hidden = true;
  ({ activity: renderFeed, charging: renderCharges, totals: renderTotals, car: renderCar, plan: renderPlan, insights: renderInsights })[state.tab]();
}
document.querySelectorAll(".tabs [data-tab]").forEach((b) => b.addEventListener("click", () => {
  choose("tab", b.dataset.tab);
  render();
}));

// --- the shown range --------------------------------------------------------

document.querySelectorAll("[data-range]").forEach((b) => b.addEventListener("click", () => {
  choose("range", b.dataset.range);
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

// --- the feed ---------------------------------------------------------------

function renderFeed() {
  const d = state.drives, list = $("list"), self = selfShare(d);
  const { grouped, trips } = tripsOf(d);
  $("count").textContent = d.length ? (grouped ? plural(trips.length, "trip") + " · " : "") + plural(d.length, "drive") : "No drives";
  $("totals").textContent = d.length
    ? miles(meters(d)) + " · " + duration(sum(d, seconds))
    : state.range === "recent" ? "Nothing in the last " + RECENT_DAYS + " days" : "Nothing recorded in this range";
  $("self-line").hidden = !self.share;
  $("self-line").textContent = self.share + "% self-driven";
  $("play-all").hidden = !d.length;
  list.replaceChildren();
  if (!d.length) return list.append(empty("Drives appear here a few seconds after the car parks."));

  const newest = d[d.length - 1], now = state.now;
  trips.reverse().forEach((drives, n) => {
    const first = drives[0], last = drives[drives.length - 1];
    // A drive still under way has not brought the car home yet, even when
    // home is where it is headed.
    const active = last === newest && now && now.driving;
    const closed = isHome(last.to) && !active;
    let into = list;
    if (grouped) {
      // The drive under way counts by where it is going.
      const stops = drives.filter((x) => !isHome(x === last && active && now.dest ? now.dest : x.to)).length;
      into = tripBox(drives, stops, !closed && last === newest);
      // Between two trips the car sat at home.
      const later = trips[n - 1];
      if (later && closed && isHome(later[0].from)) list.append(el(`<div class="between mono dim"></div>`, "At home " + duration((new Date(later[0].start) - new Date(last.end)) / 1000), ...gained(last, later[0])));
      list.append(into);
    }
    let lastDay = "";
    const stop = (end, when, at, here, battery, gain = []) => {
      const day = dayLabel(at);
      if (day !== lastDay) into.append(el(`<div class="day mono dim"></div>`, day));
      lastDay = day;
      const row = spotRow(() => openPlace(end), title(end), when);
      if (here) row.classList.add("here");
      // The battery the car had at this stop.
      if (battery != null) row.append(el(`<span class="stop-battery mono${battery < 20 ? " low" : ""}"></span>`, percent(battery)));
      row.append(...gain);
      into.append(row);
    };
    for (let i = drives.length - 1; i >= 0; i--) {
      const x = drives[i], after = drives[i + 1], arrive = time(x.end);
      const here = x === newest && now && !now.driving;
      if (x === newest && now && now.driving && now.dest) {
        // The drive under way is listed by where it is going, like a
        // finished one, with the arrival the car expects.
        const eta = now.minutes != null ? "Arriving about " + time(Date.now() + now.minutes * 60000) : "On the way now";
        stop(now.dest, eta + (now.miles != null ? " · " + roadMiles(now.miles) + " to go" : ""), new Date(), false, now.arrive);
      } else if (x === newest && now && now.driving) stop(x.to, "On the way now", x.end);
      else if (after) stop(x.to, arrive + " – " + time(after.start) + " · " + duration((new Date(after.start) - new Date(x.end)) / 1000), x.end, false, x.batteryEnd, gained(x, after));
      else stop(x.to, "Arrived " + arrive + (here ? " · here now" : ""), x.end, here, x.batteryEnd);
      into.append(legRow(x));
    }
    stop(first.from, "Left " + time(first.start), first.start, false, first.batteryStart);
  });
}

// What the battery gained while the car sat between two drives, as a green
// "+42%". Nothing when it did not charge.
function gained(before, after) {
  const up = before.batteryEnd != null && after.batteryStart != null ? Math.round(after.batteryStart - before.batteryEnd) : 0;
  return up > 1 ? [el(`<span class="gain mono"></span>`, "+" + up + "%")] : [];
}

// The frame around one trip, with its figures and a play button on top.
function tripBox(drives, stops, open) {
  const figures = el(`<span class="mono dim"></span>`, miles(meters(drives)) + " · " + duration(sum(drives, seconds)));
  if (open) figures.append(el(`<span class="live"> · in progress</span>`));
  const play = chip("Play", () => playDrives(drives));
  play.setAttribute("aria-label", "Play this trip");
  return el(`<div class="trip"></div>`, el(`<div class="trip-head"></div>`, el(`<span class="stop-main"></span>`, el(`<b></b>`, "Trip · " + plural(stops, "stop")), figures), play));
}

function legRow(x) {
  const lines = el(`<span class="leg-main"></span>`, el(`<span class="mono"></span>`, "Drove " + miles(x.meters) + " · " + duration(seconds(x))));
  // Everything else about the drive goes on a second line, so the first
  // never wraps.
  const share = x.meters ? Math.round((x.selfDrivenMeters / x.meters) * 100) : 0;
  const rest = dots(estimated(x) && "partly estimated", x.label);
  if (share > 0) lines.append(el(`<span class="mono"></span>`, el(`<span class="self"></span>`, share + "% self-driven"), (rest && " · ") + rest));
  else if (rest) lines.append(el(`<span class="mono"></span>`, rest));
  const leg = el(`<button class="leg"></button>`, marker(), lines);
  leg.setAttribute("aria-label", "Show the drive to " + title(x.to));
  leg.addEventListener("click", () => selectDrive(x));
  leg.drive = x;
  return leg;
}
