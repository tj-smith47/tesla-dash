import { $, state, sum } from "./core.js";
import { command } from "./command.js";
import { title } from "./drives.js";
import { t } from "./lang.js";
import { openPlace } from "./place.js";
import { chip, chipRow, el, empty, fieldLabel, sliderRow, spotRow, statusLine } from "./ui.js";
import { dayLabel, dots, duration, kwh, money, percent, time } from "./units.js";
import { number } from "./vitals.js";

// The charge limit, the current and the times, sent to the car. What is shown
// is the car's last report.
function chargeControl() {
  const r = state.car || {}, status = statusLine();
  const limit = sliderRow(t("charging.limit"), { id: "limit", min: 50, max: 100, value: state.limit ?? 80, format: (v) => percent(v) }, async (v) => {
    if (await command(status, { action: "limit", percent: v }, t("charging.limitSet", { limit: percent(v) }))) state.limit = v;
  });
  const buttons = chipRow([
    chip(t("charging.start"), () => command(status, { action: "start" }, t("charging.started"))),
    chip(t("charging.stop"), () => command(status, { action: "stop" }, t("charging.stopped"))),
  ]);
  // The charging current, up to what the charger and cable allow.
  const allowed = number(r, "ChargeCurrentRequestMax"), most = allowed >= 5 ? Math.round(allowed) : 48;
  const current = sliderRow(t("charging.current"), { min: 5, max: most, value: Math.round(number(r, "ChargeCurrentRequest") ?? most), format: (v) => v + " A" },
    (v) => command(status, { action: "amps", amps: v }, t("charging.currentSet", { current: v + " A" })));
  return el(`<div class="charge-control needs-charging"></div>`, limit, buttons, chargeTime(r, status), current, status);
}

// Charging that waits for a set time of night, as the car's own schedule.
function chargeTime(r, status) {
  const at = el(`<input type="time" id="charge-at" value="00:00">`);
  const note = el(`<span class="mono dim"></span>`, r.ScheduledChargingMode ? (r.ScheduledChargingMode !== "ScheduledChargingModeOff" ? t("switch.isOn") : t("switch.isOff")) : "");
  const schedule = async (on, minutes, done) => { if (await command(status, { action: "schedule", on, minutes }, done)) note.textContent = on ? t("switch.isOn") : t("switch.isOff"); };
  const set = chip(t("common.set"), () => {
    const [h, m] = at.value.split(":").map(Number);
    if (at.value) schedule(true, h * 60 + m, t("charging.waits", { time: at.value }));
  });
  return el(`<div class="plan-leave"></div>`, fieldLabel(t("charging.startAt"), "charge-at"), at, set, chip(t("common.off"), () => schedule(false, 0, t("charging.atOnce"))), note);
}

export function renderCharges() {
  const c = state.charges, list = $("list");
  $("count").textContent = c.length ? t("count.charges", { n: c.length }) : t("charging.none");
  $("totals").textContent = c.length ? dots(t("charging.added", { energy: kwh(sum(c, (x) => x.added)) }), c.some((x) => x.cost != null) && money(sum(c, (x) => x.cost || 0))) : t("range.nothing");
  list.append(chargeControl());
  let lastDay = "";
  for (const x of [...c].reverse()) {
    if (dayLabel(x.start) !== lastDay) list.append(el(`<div class="day mono dim"></div>`, lastDay = dayLabel(x.start)));
    list.append(spotRow(x.place.lat ? () => openPlace(x.place) : null, x.place.lat ? title(x.place) : t("charging.unknownPlace"),
      time(x.start) + (x.end ? " – " + time(x.end) + " · " + duration((new Date(x.end) - new Date(x.start)) / 1000) : " · " + t("charging.now")),
      dots("+" + kwh(x.added), x.batteryStart != null && x.batteryEnd != null && percent(x.batteryStart) + " → " + percent(x.batteryEnd), x.power && (x.fast ? t("charging.fast") + " · " : "") + Math.round(x.power) + " kW", x.cost != null && (x.billed ? "" : "~") + money(x.cost))));
  }
  if (!c.length) list.append(empty(t("charging.empty")));
}
