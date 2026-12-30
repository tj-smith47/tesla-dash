import { $, getJSON, state, sum } from "./core.js";
import { openPlace } from "./place.js";
import { T } from "./theme.js";
import { el, empty, heading, row, sparkline, stat, stats } from "./ui.js";
import { date, dayLabel, dayTime, far, fast, kwh, perDistance, roadMiles, temperature, time } from "./units.js";

// What the history says about the car: the battery's size over time, energy
// use by weather and speed, how it spent the week, what sentry saw.
export async function renderInsights() {
  $("count").textContent = "Insights";
  $("totals").textContent = "Loading";
  let d;
  try { d = await getJSON("api/insights"); } catch (err) { $("totals").textContent = "Could not load"; return; }
  if (state.tab !== "insights") return;
  $("totals").textContent = "From everything recorded";
  $("list").replaceChildren(...health(d.health), ...energy(d), ...week(d.states), ...sentry(d.sentry),
    ...list("Software versions", d.versions.map((v) => row(v.version, "since " + dayLabel(v.since))), "The car has not reported its version yet."));
}

// A heading over its rows, or over a line saying why there are none.
function list(title, rows, none) { return [heading(title), ...(rows.length ? rows : [empty(none)])]; }

function health(all) {
  const days = all.filter((h) => h.range != null || h.capacity != null), first = days[0], last = days[days.length - 1];
  const change = (k) => (first[k] && last[k] && days.length > 1 ? (last[k] >= first[k] ? "+" : "") + ((last[k] / first[k] - 1) * 100).toFixed(1) + "% since " + date(first.day + "T12:00") : "");
  const out = [];
  if (days.length) {
    const grid = stats();
    if (last.range != null) grid.append(stat("Full charge", far(last.range), change("range")));
    if (last.capacity != null) grid.append(stat("Pack holds", kwh(last.capacity), change("capacity")));
    const ranges = days.map((h) => h.range).filter((v) => v != null);
    if (ranges.length > 2) {
      const lo = Math.min(...ranges), hi = Math.max(...ranges), span = Math.max(hi - lo, 1);
      const line = sparkline(ranges.map((v, i) => [i / (ranges.length - 1), (v - lo) / span]), T.accent, "Range at a full charge from " + far(ranges[0]) + " to " + far(last.range));
      grid.append(el(`<div class="stat wide"><span class="mono dim">Full charge, day by day</span></div>`, line, el(`<span class="dim"></span>`, far(lo) + " to " + far(hi))));
    }
    out.push(grid);
    if (days.length < 14) out.push(empty("An estimate from the range and energy the car reports. It steadies after a few weeks of readings."));
  }
  return list("Battery health", out, "Shows once the car has reported its range above a half charge.");
}

function energy({ byTemp, bySpeed }) {
  if (!byTemp.length && !bySpeed.length) return list("Energy use", [], "Shows after a few drives of two miles or more.");
  const bars = (title, rows, label) => {
    if (!rows.length) return [];
    const top = Math.max(...rows.map((r) => r.kWh / r.miles));
    return [heading(title), el(`<div class="bars"></div>`, ...rows.map((r) => el(`<div class="bar"></div>`,
      el(`<span></span>`, label(r.from)),
      el(`<span class="track"><i style="width: ${(r.kWh / r.miles / top * 100).toFixed(1)}%"></i></span>`),
      el(`<b></b>`, perDistance(r.kWh, r.miles * 1609.344)),
      el(`<span class="mono dim"></span>`, roadMiles(r.miles)))))];
  };
  return [
    ...bars("Energy use by temperature outside", byTemp, (c) => temperature(c).replace(/°.$/, "") + "–" + temperature(c + 5)),
    ...bars("Energy use by average speed", bySpeed, (mph) => fast(mph).split(" ")[0] + "–" + fast(mph + 10)),
  ];
}

function week(states) {
  const length = (s) => new Date(s.to) - new Date(s.from), out = [];
  if (sum(states, length)) {
    const strip = el(`<div class="strip" role="img"></div>`, ...states.map((s) => {
      const part = el(`<i class="${s.state}"></i>`);
      part.style.flexGrow = length(s);
      part.title = s.state + " " + dayTime(s.from) + " – " + time(s.to);
      return part;
    }));
    const legend = el(`<div class="legend mono"></div>`);
    for (const [k, name] of Object.entries({ driving: "Driving", charging: "Charging", awake: "Awake", asleep: "Asleep" })) {
      const hours = sum(states.filter((s) => s.state === k), length) / 3600000;
      if (hours) legend.append(el(`<span><i class="${k}"></i></span>`, el(`<span></span>`, name + " " + (hours < 10 ? hours.toFixed(1) : Math.round(hours)) + " h")));
    }
    strip.setAttribute("aria-label", legend.textContent);
    out.push(strip, legend, empty("Asleep is a guess: the car is taken to be asleep when it reports nothing for 20 minutes."));
  }
  return list("The last seven days", out, "Nothing recorded yet.");
}

function sentry(events) {
  return list("Sentry events", events.map((e) => {
    const line = row(e.kind === "alarm" ? "Alarm went off" : "Noticed something nearby", dayTime(e.at) + (e.place ? " · " + e.place : ""));
    if (!e.lat) return line;
    line.classList.add("link");
    line.tabIndex = 0;
    line.addEventListener("click", () => openPlace({ name: e.place || "", address: "", lat: e.lat, lon: e.lon, saved: false }));
    return line;
  }), "Nothing seen. Whatever Sentry notices is listed here from now on.");
}
