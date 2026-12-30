import { $, getJSON, reason, state, sum } from "./core.js";
import { t } from "./lang.js";
import { openPlace } from "./place.js";
import { T } from "./theme.js";
import { chart, el, empty, heading, more, row, sparkline, stat, stats } from "./ui.js";
import { date, dayLabel, dayTime, dayWords, dots, far, fast, figure, kwh, percent, perDistance, roadMiles, temperature, time } from "./units.js";

// What the history says about the car: the battery's size over time, energy
// use by weather and speed, how it spent the week, what sentry saw.
export async function renderInsights() {
  $("count").textContent = t("tabs.insights");
  $("totals").textContent = t("common.loading");
  let d;
  try { d = await getJSON("api/insights"); } catch (err) { $("totals").textContent = t("common.loadFailed"); return; }
  if (state.tab !== "insights") return;
  $("totals").textContent = t("insights.from");
  $("list").replaceChildren(...health(d.health), ...energy(d), ...week(d.states), ...sentry(d.sentry),
    ...list(t("insights.versions"), d.versions.map((v) => row(v.version, t("insights.since", { when: dayWords(v.since) }))), t("insights.noVersions")), notes);
  if (!noted) showNotes();
}

// What is new in the software the car runs. Tesla is asked once a visit.
const notes = el(`<div class="needs-sender release"></div>`);
let noted = false;
async function showNotes() {
  noted = true;
  notes.replaceChildren(heading(t("notes.title")), empty(t("common.loading")));
  let rows;
  try {
    rows = (await getJSON("api/notes")).map((n) => more(dots(n.title, n.version), el(`<p class="notes"></p>`, n.text)));
  } catch (err) {
    noted = false;
    return notes.replaceChildren(heading(t("notes.title")), empty(reason(err)));
  }
  notes.replaceChildren(...list(t("notes.title"), rows, t("notes.none")));
}

// A heading over its rows, or over a line saying why there are none.
function list(title, rows, none) { return [heading(title), ...(rows.length ? rows : [empty(none)])]; }

function health(all) {
  const days = all.filter((h) => h.range != null || h.capacity != null), first = days[0], last = days[days.length - 1];
  const change = (k) => (first[k] && last[k] && days.length > 1 ? (last[k] >= first[k] ? "+" : "") + percent((last[k] / first[k] - 1) * 100, true) + " " + t("insights.since", { when: date(first.day + "T12:00") }) : "");
  const out = [];
  if (days.length) {
    const grid = stats();
    if (last.range != null) grid.append(stat(t("insights.fullCharge"), far(last.range), change("range")));
    if (last.capacity != null) grid.append(stat(t("insights.capacity"), kwh(last.capacity), change("capacity")));
    const ranges = days.map((h) => h.range).filter((v) => v != null);
    if (ranges.length > 2) {
      const lo = Math.min(...ranges), hi = Math.max(...ranges), span = Math.max(hi - lo, 1);
      const line = sparkline(ranges.map((v, i) => [i / (ranges.length - 1), (v - lo) / span]), T.accent, t("insights.rangeGraph", { first: far(ranges[0]), last: far(ranges[ranges.length - 1]) }));
      grid.append(chart(t("insights.byDay"), line, far(lo) + " – " + far(hi)));
    }
    out.push(grid);
    if (days.length < 14) out.push(empty(t("insights.estimate")));
  }
  return list(t("insights.health"), out, t("insights.noHealth"));
}

function energy({ byTemp, bySpeed }) {
  if (!byTemp.length && !bySpeed.length) return list(t("insights.energy"), [], t("insights.noEnergy", { distance: roadMiles(2) }));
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
    ...bars(t("insights.byTemperature"), byTemp, (c) => temperature(c).replace(/°.$/, "") + "–" + temperature(c + 5)),
    ...bars(t("insights.bySpeed"), bySpeed, (mph) => fast(mph).split(" ")[0] + "–" + fast(mph + 10)),
  ];
}

function week(states) {
  const names = { driving: t("now.driving"), charging: t("charge.charging"), awake: t("insights.awake"), asleep: t("insights.asleep") };
  const length = (s) => new Date(s.to) - new Date(s.from), out = [];
  if (sum(states, length)) {
    const strip = el(`<div class="strip" role="img"></div>`, ...states.map((s) => {
      const part = el(`<i class="${s.state}"></i>`);
      part.style.flexGrow = length(s);
      part.title = (names[s.state] || s.state) + " " + dayTime(s.from) + " – " + time(s.to);
      return part;
    }));
    const legend = el(`<div class="legend mono"></div>`);
    for (const [k, name] of Object.entries(names)) {
      const hours = sum(states.filter((s) => s.state === k), length) / 3600000;
      if (hours) legend.append(el(`<span><i class="${k}"></i></span>`, el(`<span></span>`, name + " " + t("duration.onlyHours", { h: figure(hours) }))));
    }
    strip.setAttribute("aria-label", legend.textContent);
    out.push(strip, legend, empty(t("insights.asleepNote")));
  }
  return list(t("insights.week"), out, t("insights.nothing"));
}

function sentry(events) {
  return list(t("insights.sentry"), events.map((e) => {
    const line = row(e.kind === "alarm" ? t("insights.alarm") : t("insights.noticed"), dayLabel(e.at) + " " + time(e.at) + (e.place ? " · " + e.place : ""));
    if (!e.lat) return line;
    line.classList.add("link");
    line.tabIndex = 0;
    line.addEventListener("click", () => openPlace({ name: e.place || "", address: "", lat: e.lat, lon: e.lon, saved: false }));
    return line;
  }), t("insights.noSentry"));
}
