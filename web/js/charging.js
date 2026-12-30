import { $, state, sum } from "./core.js";
import { command } from "./command.js";
import { title } from "./drives.js";
import { openPlace } from "./place.js";
import { chip, chipRow, el, empty, fieldLabel, sliderRow, spotRow, statusLine } from "./ui.js";
import { dayLabel, dots, duration, kwh, money, percent, plural, time } from "./units.js";
import { number } from "./vitals.js";

// The charge limit, the current and the times, sent to the car. What is shown
// is the car's last report.
function chargeControl() {
  const r = state.car || {}, status = statusLine();
  const limit = sliderRow("Charge limit", { id: "limit", min: 50, max: 100, value: state.limit ?? 80, unit: "%" }, async (v) => {
    if (await command(status, { action: "limit", percent: v }, "Limit set to " + v + "%")) state.limit = v;
  });
  const buttons = chipRow([
    chip("Start charging", () => command(status, { action: "start" }, "Charging started")),
    chip("Stop charging", () => command(status, { action: "stop" }, "Charging stopped")),
  ]);
  // The charging current, up to what the charger and cable allow.
  const allowed = number(r, "ChargeCurrentRequestMax"), most = allowed >= 5 ? Math.round(allowed) : 48;
  const current = sliderRow("Charging current", { min: 5, max: most, value: Math.round(number(r, "ChargeCurrentRequest") ?? most), unit: " A" },
    (v) => command(status, { action: "amps", amps: v }, "Charging current set to " + v + " A"));
  return el(`<div class="charge-control needs-charging"></div>`, limit, buttons, chargeTime(r, status), current, status);
}

// Charging that waits for a set time of night, as the car's own schedule.
function chargeTime(r, status) {
  const at = el(`<input type="time" id="charge-at" value="00:00">`);
  const note = el(`<span class="mono dim"></span>`, r.ScheduledChargingMode ? (r.ScheduledChargingMode !== "ScheduledChargingModeOff" ? "on" : "off") : "");
  const schedule = async (on, minutes, done) => { if (await command(status, { action: "schedule", on, minutes }, done)) note.textContent = on ? "on" : "off"; };
  const set = chip("Set", () => {
    const [h, m] = at.value.split(":").map(Number);
    if (at.value) schedule(true, h * 60 + m, "Charging waits until " + at.value);
  });
  return el(`<div class="plan-leave"></div>`, fieldLabel("Start charging at", "charge-at"), at, set, chip("Off", () => schedule(false, 0, "Charging starts when plugged in")), note);
}

export function renderCharges() {
  const c = state.charges, list = $("list");
  $("count").textContent = c.length ? plural(c.length, "charge") : "No charging";
  $("totals").textContent = c.length ? dots(kwh(sum(c, (x) => x.added)) + " added", c.some((x) => x.cost != null) && money(sum(c, (x) => x.cost || 0))) : "Nothing recorded in this range";
  list.append(chargeControl());
  let lastDay = "";
  for (const x of [...c].reverse()) {
    if (dayLabel(x.start) !== lastDay) list.append(el(`<div class="day mono dim"></div>`, lastDay = dayLabel(x.start)));
    list.append(spotRow(x.place.lat ? () => openPlace(x.place) : null, x.place.lat ? title(x.place) : "Unknown place",
      time(x.start) + (x.end ? " – " + time(x.end) + " · " + duration((new Date(x.end) - new Date(x.start)) / 1000) : " · charging now"),
      dots("+" + kwh(x.added), x.batteryStart != null && x.batteryEnd != null && percent(x.batteryStart) + " → " + percent(x.batteryEnd), x.power && (x.fast ? "fast · " : "") + Math.round(x.power) + " kW", x.cost != null && (x.billed ? "" : "~") + money(x.cost))));
  }
  if (!c.length) list.append(empty("Charging sessions appear here from the car's next charge on."));
}
