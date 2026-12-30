import { $, CAR, NEAR_METERS, RECENT_DAYS, addDays, bounds, call, choose, getJSON, groupBy, json, startOfDay, state, sum } from "./core.js";
import { apart, efficiency, meters, seconds, selfShare, title, tripsOf } from "./drives.js";
import { t } from "./lang.js";
import { openPlace } from "./place.js";
import { chip, chipRow, el, heading, spotRow, stat, stats } from "./ui.js";
import { date, dayLetter, dots, duration, kwh, miles, money, moneyPerDistance, percent, rangeLabel } from "./units.js";

export function renderTotals() {
  const d = state.drives, c = state.charges, list = $("list"), [from, to] = bounds();
  const self = selfShare(d), used = sum(d, (x) => x.energyUsed || 0), { grouped, trips } = tripsOf(d);
  const priced = c.some((x) => x.cost != null), cost = sum(c, (x) => x.cost || 0);
  $("count").textContent = t("tabs.totals");
  $("totals").textContent = state.range === "recent" ? t("range.last", { days: RECENT_DAYS }) : rangeLabel();
  list.append(stats(
    stat(t("drive.distance"), miles(meters(d)), dots(grouped && t("count.trips", { n: trips.length }), t("count.drives", { n: d.length }))),
    stat(t("totals.time"), d.length ? duration(sum(d, seconds)) : t("duration.minutes", { m: 0 })),
    stat(t("drive.selfDriven"), percent(self.share), self.meters ? t("totals.recorded", { distance: miles(self.meters) }) : ""),
    stat(t("totals.energy"), used ? kwh(used) : t("common.noData"), efficiency(d)),
    stat(t("totals.charged"), c.length ? kwh(sum(c, (x) => x.added)) : "0 kWh", t("count.sessions", { n: c.length })),
    stat(t("totals.cost"), priced ? money(cost) : t("common.noData"), priced && meters(d) > 800 ? moneyPerDistance(cost, meters(d)) : ""),
  ));

  // Arrivals grouped by spot, most visited first.
  const spots = [];
  for (const x of d) {
    const spot = spots.find((o) => apart(o.end, x.to) <= NEAR_METERS);
    if (spot) spot.n++; else spots.push({ end: x.to, n: 1 });
  }
  if (spots.length) list.append(heading(t("totals.visited")));
  for (const spot of spots.sort((a, b) => b.n - a.n).slice(0, 5)) list.append(spotRow(() => openPlace(spot.end), title(spot.end), t("count.visits", { n: spot.n })));

  const byLabel = groupBy(d.filter((x) => x.label), (x) => x.label);
  if (byLabel.size) list.append(heading(t("totals.byLabel")), stats(...[...byLabel].map(([label, drives]) => stat(label, miles(meters(drives)), t("count.drives", { n: drives.length })))));

  if (state.range !== "day") list.append(heading(t("totals.byDay")), calendar(d, from, to));
  const file = "api/export?" + new URLSearchParams({ from: from.toISOString(), to: to.toISOString(), ...(CAR ? { car: CAR } : {}) });
  list.append(download(t("totals.exportDrives"), file, "drives.csv"), download(t("totals.exportRoutes"), file + "&format=gpx", "drives.gpx"), sharing(d, from, to));
}

function download(label, href, name) { return Object.assign(el(`<a class="chip export"></a>`, label), { href, download: name }); }

// Each day of the range, shaded by how far the car went.
function calendar(drives, from, to) {
  const perDay = groupBy(drives, (x) => +startOfDay(new Date(x.start)));
  const most = Math.max(1, ...[...perDay.values()].map(meters));
  const sunday = addDays(from, -from.getDay());
  const cal = el(`<div class="cal"></div>`, ...[0, 1, 2, 3, 4, 5, 6].map((i) => el(`<span class="mono dim" aria-hidden="true"></span>`, dayLetter(addDays(sunday, i)))));
  for (let i = 0; i < from.getDay(); i++) cal.append(el(`<span></span>`));
  for (let day = from; day < to; day = addDays(day, 1)) {
    const when = day, done = perDay.get(+day), cell = el(`<button><i></i><b>${day.getDate()}</b></button>`);
    cell.firstChild.style.opacity = done ? 0.15 + 0.6 * (meters(done) / most) : 0;
    cell.title = date(day) + ": " + (done ? miles(meters(done)) + ", " + t("count.drives", { n: done.length }) : t("feed.none"));
    cell.setAttribute("aria-label", cell.title);
    cell.addEventListener("click", () => {
      state.anchor = when;
      choose("tab", "activity");
      document.querySelector('[data-range="day"]').click();
    });
    cal.append(cell);
  }
  return cal;
}

// Links that show the drives of a range to anyone who has one.
function sharing(drives, from, to) {
  const links = el(`<div class="links"></div>`);
  const refresh = () => getJSON("api/shares").then((shares) => links.replaceChildren(...shares.map((s) => {
    const box = el(`<input readonly>`);
    box.setAttribute("aria-label", t("share.link"));
    box.value = location.origin + "/s/" + s.token + "/";
    const copy = chip(t("share.copy"), () => navigator.clipboard.writeText(box.value).then(() => { copy.textContent = t("share.copied"); }, () => box.select()));
    const revoke = chip(t("share.revoke"), () => call("api/shares/" + s.token, { method: "DELETE" }).then(refresh).catch(() => {}));
    return el(`<div class="link"></div>`, box, copy, revoke, el(`<span class="mono dim"></span>`, date(s.from) + " – " + date(s.to) + " · " + t("share.until", { date: date(s.expires) })));
  })));
  const share = chip(t("share.create", { days: 7 }), () => getJSON("api/shares", json("POST", { from: from.toISOString(), to: to.toISOString(), days: 7 })).then(refresh).catch(() => {}));
  share.disabled = !drives.length;
  refresh().catch(() => {});
  return el(`<div class="sharing"></div>`, heading(t("share.title")), chipRow([share]), links);
}
