import { $, getJSON, state } from "./core.js";
import { el } from "./ui.js";
import { dots, duration, far, percent, pressure, temperature } from "./units.js";

const ICONS = {
  Battery: '<rect x="1.5" y="4.5" width="11" height="7" rx="2"/><path d="M14.5 7 V9" stroke-linecap="round"/>',
  Charging: '<path d="M9 1.5 L4 9 H7.5 L7 14.5 L12 7 H8.5 Z" fill="currentColor" stroke="none"/>',
  Tires: '<circle cx="8" cy="8" r="6"/><circle cx="8" cy="8" r="2"/>',
  Cabin: '<path d="M6.5 9.5 V3.5 a1.5 1.5 0 0 1 3 0 V9.5 a3 3 0 1 1 -3 0 Z"/>',
  Doors: '<rect x="3.5" y="7" width="9" height="6.5" rx="1.5"/><path d="M5.5 7 V5 a2.5 2.5 0 0 1 5 0 V7"/>',
};
// One segment of the bar: an icon, the figure, and a quiet note. With a tab
// it is also a button that opens that tab, where the matching controls are.
function vital(name, value, note = "", { warn, tab, hint } = {}) {
  const c = el(`<div class="vital${warn ? " warn" : ""}"><svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round">${ICONS[name]}</svg></div>`, el(`<b></b>`, value), el(`<span class="dim"></span>`, note));
  c.setAttribute("aria-label", [name, value, note].filter(Boolean).join(", "));
  c.title = hint || name;
  if (!tab) return c;
  c.setAttribute("role", "button");
  c.tabIndex = 0;
  c.addEventListener("click", () => {
    $("side").setAttribute("data-open", "");
    document.querySelector(`.tabs [data-tab="${tab}"]`).click();
  });
  c.addEventListener("keydown", (e) => { if (e.key === "Enter") c.click(); });
  return c;
}

const CHARGE = { DetailedChargeStateCharging: "Charging", DetailedChargeStateStarting: "Starting", DetailedChargeStateComplete: "Charged", DetailedChargeStateStopped: "Plugged in", DetailedChargeStateNoPower: "No power", DetailedChargeStateDisconnected: "Unplugged" };
const CLIMATE = { HvacPowerStateOn: "climate on", HvacPowerStatePrecondition: "preconditioning", HvacPowerStateOverheatProtect: "overheat protection", HvacPowerStateOff: "climate off" };

// A reading that is a number, else null.
export function number(readings, key) { return typeof readings[key] === "number" ? readings[key] : null; }

// The car's figures an owner checks most, in a bar along the map: battery and
// range, charging, tires, temperature.
export async function refreshVitals() {
  let car;
  try { car = await getJSON("api/car"); } catch (err) { return; }
  const r = car.readings, num = (k) => number(r, k), cells = [];
  state.car = r;
  const limit = num("ChargeLimitSoc"), battery = num("BatteryLevel");
  if (limit != null) state.limit = Math.round(limit);
  if (battery != null) cells.push(vital("Battery", percent(battery), num("RatedRange") != null ? far(num("RatedRange")) : "", { warn: battery < 20 }));

  const charge = CHARGE[r.DetailedChargeState];
  if (charge) {
    const power = (num("ACChargingPower") || 0) + (num("DCChargingPower") || 0), left = num("TimeToFullCharge");
    const note = charge === "Charging" ? dots(power && Math.round(power) + " kW", left && duration(left * 3600) + " left") : limit != null ? "limit " + percent(limit) : "";
    cells.push(vital("Charging", charge, note, { tab: "charging", hint: "Charging and the charge limit" }));
  }

  const tires = ["Fl", "Fr", "Rl", "Rr"].map((k) => num("TpmsPressure" + k)).filter((v) => v != null);
  if (tires.length) {
    const want = num("TpmsRecommendedFront"), low = Math.min(...tires), high = pressure(Math.max(...tires));
    cells.push(vital("Tires", pressure(low) === high ? high : pressure(low).split(" ")[0] + "–" + high, "", { warn: want && low < want * 0.85 }));
  }

  const inside = num("InsideTemp"), outside = num("OutsideTemp");
  if (num("HvacLeftTemperatureRequest") != null) state.cabinTarget = num("HvacLeftTemperatureRequest");
  if (inside != null || outside != null) {
    state.climateOn = !!r.HvacPower && r.HvacPower !== "HvacPowerStateOff";
    cells.push(vital("Cabin", inside != null ? temperature(inside) : "No data", dots(CLIMATE[r.HvacPower], outside != null && temperature(outside) + " out"), { tab: "car", hint: "Climate control" }));
  }

  const sentry = r.SentryMode ? (r.SentryMode === "SentryModeStateOff" ? "sentry off" : "sentry on") : "";
  if (typeof r.Locked === "boolean") cells.push(vital("Doors", r.Locked ? "Locked" : "Unlocked", sentry, { warn: !r.Locked, tab: "car", hint: "Sentry mode" }));
  $("vitals").replaceChildren(...cells);
  $("vitals").hidden = !cells.length || !state.vehicle;
}
