import { $, CAR, getJSON, reason, state, sum } from "./core.js";
import { command } from "./command.js";
import { title } from "./drives.js";
import { t } from "./lang.js";
import { openPlace } from "./place.js";
import { schedules } from "./schedules.js";
import { T } from "./theme.js";
import { chart, chip, chipRow, download, el, empty, inParts, moreFrom, row, sliderRow, sparkline, spotRow, statusLine } from "./ui.js";
import { date, dayLabel, dots, duration, kwh, money, percent, time } from "./units.js";
import { number } from "./vitals.js";

// One button for the charge port, saying what a press does now.
function port(open) {
  const b = chip("", async () => {
    if (await command(b.closest(".charge-control").querySelector("[role=status]"), { action: "port", on: !open }, open ? t("body.portClosed") : t("body.portOpened"))) show(open = !open);
  }, "needs-commands");
  const show = () => { b.textContent = open ? t("body.closePort") : t("body.openPort"); };
  show();
  return b;
}

// The charge limit, the current and the schedules, sent to the car. What is shown
// is the car's last report.
function chargeControl() {
  const r = state.car || {}, status = statusLine();
  const limit = sliderRow(t("charging.limit"), { id: "limit", min: 50, max: 100, value: state.limit ?? 80, format: (v) => percent(v) }, async (v) => {
    if (await command(status, { action: "limit", percent: v }, t("charging.limitSet", { limit: percent(v) }))) state.limit = v;
  });
  const buttons = chipRow([
    chip(t("charging.start"), () => command(status, { action: "start" }, t("charging.started"))),
    chip(t("charging.stop"), () => command(status, { action: "stop" }, t("charging.stopped"))),
    port(r.ChargePortDoorOpen === true),
  ]);
  // The charging current, up to what the charger and cable allow.
  const allowed = number(r, "ChargeCurrentRequestMax"), most = allowed >= 5 ? Math.round(allowed) : 48;
  const current = sliderRow(t("charging.current"), { min: 5, max: most, value: Math.round(number(r, "ChargeCurrentRequest") ?? most), format: (v) => v + " A" },
    (v) => command(status, { action: "amps", amps: v }, t("charging.currentSet", { current: v + " A" })));
  return el(`<div class="charge-control needs-charging"></div>`, limit, buttons, current, status, schedules("charge", t("schedule.charging")));
}

// What Tesla billed, each with its PDF.
async function receipts() {
  const rows = (await getJSON("api/receipts")).map((x) => {
    const line = row(x.site, dots(date(x.start), kwh(x.kwh), money(x.cost)));
    if (x.id) line.append(download(t("receipts.pdf"), "api/invoice/" + encodeURIComponent(x.id) + (CAR ? "?car=" + CAR : ""), ""));
    return line;
  });
  return rows.length ? rows : [empty(t("receipts.none"))];
}

// Opens or closes a session's charging curve under its row: the power
// against the battery level.
async function toggleCurve(x, line) {
  const open = line.getAttribute("aria-expanded") !== "true";
  line.setAttribute("aria-expanded", open);
  if (!open) return line.nextElementSibling.remove();
  const box = el(`<div class="curve"></div>`, empty(t("common.loading")));
  line.after(box);
  let shown;
  try {
    const points = await getJSON("api/curve?" + new URLSearchParams({ from: x.start, ...(x.end ? { to: x.end } : {}) }));
    const levels = points.map(([level]) => level), lo = Math.min(...levels), hi = Math.max(...levels), most = Math.max(...points.map(([, kW]) => kW));
    const range = percent(lo) + " – " + percent(hi), label = t("curve.title", { power: Math.round(most) + " kW" });
    shown = points.length < 3 || lo === hi ? empty(t("curve.few")) : chart(label, sparkline(points.map(([level, kW]) => [(level - lo) / (hi - lo), kW / most]), T.accent, label + ", " + range), range);
  } catch (err) { shown = empty(reason(err)); }
  box.replaceChildren(shown, ...(x.place.lat ? [chipRow([chip(t("curve.place"), () => openPlace(x.place))])] : []));
}

export function renderCharges() {
  const c = state.charges, list = $("list");
  $("count").textContent = c.length ? t("count.charges", { n: c.length }) : t("charging.none");
  $("totals").textContent = c.length ? dots(t("charging.added", { energy: kwh(sum(c, (x) => x.added)) }), c.some((x) => x.cost != null) && money(sum(c, (x) => x.cost || 0))) : t("range.nothing");
  list.append(chargeControl(), el(`<div class="charge-control needs-sender"></div>`, moreFrom(t("receipts.title"), receipts)));
  if (!c.length) return list.append(empty(t("charging.empty")));
  inParts(list, sessions(c, list), "charging");
}

function* sessions(c, list) {
  let lastDay = "";
  for (const x of [...c].reverse()) {
    if (dayLabel(x.start) !== lastDay) list.append(el(`<div class="day mono dim"></div>`, lastDay = dayLabel(x.start)));
    const line = spotRow(() => toggleCurve(x, line), x.place.lat ? title(x.place) : t("charging.unknownPlace"),
      time(x.start) + (x.end ? " – " + time(x.end) + " · " + duration((new Date(x.end) - new Date(x.start)) / 1000) : " · " + t("charging.now")),
      dots("+" + kwh(x.added), x.batteryStart != null && x.batteryEnd != null && percent(x.batteryStart) + " → " + percent(x.batteryEnd), x.power && (x.fast ? t("charging.fast") + " · " : "") + Math.round(x.power) + " kW", x.cost != null && (x.billed ? "" : "~") + money(x.cost)));
    line.setAttribute("aria-expanded", false);
    list.append(line);
    yield;
  }
}
