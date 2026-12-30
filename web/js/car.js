import { $, getJSON, state } from "./core.js";
import { command, commandSwitch } from "./command.js";
import { t } from "./lang.js";
import { chip, chipRow, el, fieldLabel, more, pick, segments, sliderRow, stat, stats, statusLine, switchRow } from "./ui.js";
import { U, dayTime, dots, duration, far, percent, pressure, temperature } from "./units.js";
import { number } from "./vitals.js";

const control = (...nodes) => el(`<div class="charge-control"></div>`, ...nodes);

// Climate on and off, the cabin temperature, the seats and the rest of the
// cabin. What the car last reported is shown, where it reports it.
function climateControl() {
  const r = state.car || {}, status = statusLine();
  const toggle = (label, on, send) => commandSwitch(status, label, on, send);
  const running = (key) => r[key] && r[key] !== key + "StateOff";
  // The target is kept in Celsius, as the car takes it, in half degrees.
  const metric = U.temperature === "C", target = state.cabinTarget;
  const scale = metric ? { min: 15, max: 28, step: 0.5, value: target ?? 21, format: temperature } : { min: 60, max: 82, value: target == null ? 70 : Math.round(target * 9 / 5 + 32), format: (f) => temperature((f - 32) * 5 / 9) };
  const cabin = sliderRow(t("climate.temperature"), { id: "cabin-temp", ...scale }, async (v) => {
    const celsius = metric ? v : Math.round((v - 32) * 5 / 9 * 2) / 2;
    if (await command(status, { action: "temp", celsius }, t("climate.temperatureSet", { value: scale.format(v) }))) state.cabinTarget = celsius;
  });
  const keep = pick(t("keep.title"), segments([[0, t("common.off")], [1, t("keep.keep")], [2, t("keep.dog")], [3, t("keep.camp")]],
    { ClimateKeeperModeStateOff: 0, ClimateKeeperModeStateOn: 1, ClimateKeeperModeStateDog: 2, ClimateKeeperModeStateParty: 3 }[r.ClimateKeeperMode],
    (level, name) => command(status, { action: "keep", level }, t("keep.set", { mode: name }))));
  keep.classList.add("stack");
  const box = control(
    cabin,
    toggle(t("climate.title"), state.climateOn, (on) => ({ action: on ? "climate_on" : "climate_off" })),
    more(t("climate.more"),
      seatControl(r, status),
      toggle(t("climate.wheel"), number(r, "HvacSteeringWheelHeatLevel") > 0, (on) => ({ action: "wheel_heat", on })),
      toggle(t("climate.defrost"), running("DefrostMode"), (on) => ({ action: "defrost", on })),
      toggle(t("climate.overheat"), running("CabinOverheatProtectionMode"), (on) => ({ action: "overheat", on })),
      keep),
    status);
  box.classList.add("needs-commands");
  return box;
}

// The seats, laid out as they sit in the car. A seat is off, heated,
// cooled or left to the car, never two at once, so each has one setting:
// pick a seat, then what it should do.
function seatControl(r, status) {
  const level = (k) => number(r, k) || 0;
  const seats = [
    { id: 0, name: t("seat.driver"), heat: "SeatHeaterLeft", cool: "ClimateSeatCoolingFrontLeft", front: true },
    { id: 1, name: t("seat.passenger"), heat: "SeatHeaterRight", cool: "ClimateSeatCoolingFrontRight", front: true },
    { id: 2, name: t("seat.rearLeft"), heat: "SeatHeaterRearLeft" },
    { id: 4, name: t("seat.rearMiddle"), heat: "SeatHeaterRearCenter" },
    { id: 5, name: t("seat.rearRight"), heat: "SeatHeaterRearRight" },
  ];
  for (const s of seats) {
    s.mode = level(s.heat) ? "heat" : s.cool && level(s.cool) ? "cool" : "off";
    s.level = level(s.heat) || (s.cool && level(s.cool)) || 2;
  }
  const strength = ["", t("seat.low"), t("seat.medium"), t("seat.high")];
  const says = (s) => ({ off: t("common.off"), auto: t("seat.auto"), heat: t("seat.heat") + " · " + strength[s.level], cool: t("seat.cool") + " · " + strength[s.level] }[s.mode]);
  const cabin = el(`<div class="seats"><div class="seat-grid" role="radiogroup"></div><div class="seat-edit"></div></div>`);
  const [grid, edit] = cabin.children;
  grid.setAttribute("aria-label", t("seat.title"));
  let picked = seats[0];
  const sent = (mode, seat, lvl) => (mode === "auto" ? { action: "seat_auto", seat, on: !!lvl } : { action: "seat_" + mode, seat, level: lvl });
  // Whatever the seat is doing now is switched off before the new setting,
  // since the car keeps heat, cooling and auto as separate switches.
  const apply = async (s, mode, lvl) => {
    const sends = [];
    if (s.mode !== "off" && s.mode !== mode) sends.push(sent(s.mode, s.id, 0));
    if (mode !== "off") sends.push(sent(mode, s.id, lvl));
    for (const body of sends) if (!(await command(status, body, t("seat.set", { seat: s.name, setting: says({ mode, level: lvl }) })))) return;
    s.mode = mode;
    s.level = lvl;
    draw();
  };
  const draw = () => {
    grid.replaceChildren(...seats.map((s) => {
      const b = el(`<button class="seat${s.front ? " front" : ""}" role="radio" data-mode="${s.mode}" aria-checked="${s === picked}"></button>`, el(`<b></b>`, s.name), el(`<span class="mono"></span>`, says(s)));
      b.addEventListener("click", () => { picked = s; draw(); });
      return b;
    }));
    const modes = segments([["off", t("common.off")], ["heat", t("seat.heat")], ...(picked.front ? [["cool", t("seat.cool")], ["auto", t("seat.auto")]] : [])], picked.mode, (mode) => apply(picked, mode, picked.level), t("seat.label", { seat: picked.name }));
    const levels = segments([1, 2, 3].map((n) => [n, strength[n]]), picked.level, (n) => apply(picked, picked.mode, n), t("seat.strength"));
    levels.hidden = picked.mode !== "heat" && picked.mode !== "cool";
    edit.replaceChildren(modes, levels);
  };
  draw();
  return cabin;
}

// Locks, sentry, trunks, windows, lights and horn. The ones that open the car ask
// first.
function bodyControl() {
  const status = statusLine();
  const lock = switchRow(t("doors.locked"), (state.car || {}).Locked !== false, async (want) => {
    if (!want && !confirm(t("doors.askUnlock"))) return;
    if (await command(status, { action: want ? "lock" : "unlock" }, want ? t("doors.locked") : t("doors.unlocked"))) return want;
  });
  const buttons = [
    [t("body.openTrunk"), { action: "trunk", which: "rear" }, t("body.trunkOpened"), t("body.askTrunk")],
    [t("body.openFrunk"), { action: "trunk", which: "front" }, t("body.frunkOpened"), t("body.askFrunk")],
    [t("body.ventWindows"), { action: "windows", on: true }, t("body.windowsVented"), t("body.askVent")],
    [t("body.closeWindows"), { action: "windows", on: false }, t("body.windowsClosed")],
    [t("body.openPort"), { action: "port", on: true }, t("body.portOpened")],
    [t("body.closePort"), { action: "port", on: false }, t("body.portClosed")],
    [t("body.flash"), { action: "flash" }, t("body.flashed")],
    [t("body.honk"), { action: "honk" }, t("body.honked")],
  ].map(([label, body, done, ask]) => chip(label, () => { if (!ask || confirm(ask)) command(status, body, done); }));
  const r = state.car || {};
  const sentry = commandSwitch(status, t("sentry.mode"), r.SentryMode && r.SentryMode !== "SentryModeStateOff", (on) => ({ action: "sentry", on }));
  const box = control(lock, sentry, more(t("body.title"), chipRow(buttons)), status);
  box.classList.add("needs-commands");
  return box;
}

// A downloaded update waits for the owner to say when to install it.
function updateControl(r) {
  const waiting = typeof r.SoftwareUpdateVersion === "string" ? r.SoftwareUpdateVersion.trim() : "";
  if (!waiting || waiting === r.Version) return null;
  const status = statusLine(), at = el(`<input type="time" id="install-at">`);
  // The car reports 1% installed when no install has started.
  const share = (k) => r[k] > 1 && r[k] < 100 && percent(r[k]);
  const downloaded = share("SoftwareUpdateDownloadPercentComplete"), installed = share("SoftwareUpdateInstallationPercentComplete");
  const start = number(r, "SoftwareUpdateScheduledStartTime"), takes = number(r, "SoftwareUpdateExpectedDurationMinutes");
  const detail = dots(downloaded && t("update.downloading", { share: downloaded }), installed && t("update.installing", { share: installed }), start > Date.now() / 1000 && t("update.installs", { when: dayTime(start * 1000) }), takes > 0 && t("update.takes", { duration: duration(takes * 60) }));
  const install = (minutes, done) => command(status, { action: "update", minutes }, done);
  const set = chip(t("common.set"), () => {
    if (!at.value) return at.focus();
    // The next time the clock reads that, today or tomorrow.
    const [h, m] = at.value.split(":").map(Number), when = new Date();
    when.setHours(h, m, 0, 0);
    if (when <= new Date()) when.setDate(when.getDate() + 1);
    install(Math.round((when - new Date()) / 60000), t("update.set", { when: dayTime(when) }));
  });
  return control(
    fieldLabel(t("update.title")), el(`<b></b>`, waiting),
    el(`<p class="mono dim"></p>`, detail || t("update.ready")),
    el(`<div class="plan-leave needs-commands"></div>`,
      chip(t("update.now"), () => install(2, t("update.soon")), "primary"),
      chip(t("common.cancel"), () => command(status, { action: "update_cancel" }, t("update.cancelled"))),
      fieldLabel(t("update.at"), "install-at"), at, set),
    status);
}

function readings(car) {
  const r = car.readings, drain = car.drainPerDay;
  const show = (label, key, format, note) => stat(label, number(r, key) != null ? format(r[key]) : t("common.noData"), note);
  const tire = (k) => (number(r, k) != null ? pressure(r[k]) : t("common.noData"));
  const tires = [[t("tires.frontLeft"), "Fl"], [t("tires.frontRight"), "Fr"], [t("tires.rearLeft"), "Rl"], [t("tires.rearRight"), "Rr"]].map(([label, k]) => el(`<span></span>`, el(`<span class="dim"></span>`, label), el(`<span></span>`, tire("TpmsPressure" + k))));
  return stats(
    show(t("readings.battery"), "BatteryLevel", (v) => percent(v), number(r, "ChargeLimitSoc") != null ? t("readings.chargesTo", { limit: percent(r.ChargeLimitSoc) }) : ""),
    drain != null ? stat(t("readings.drain"), t("readings.perDay", { share: percent(drain, true) }), t("readings.lastWeek")) : stat(t("readings.drain"), t("readings.unknown"), t("readings.needsHours")),
    show(t("readings.range"), "RatedRange", far),
    show(t("readings.odometer"), "Odometer", far),
    show(t("readings.cabin"), "InsideTemp", temperature),
    show(t("readings.outside"), "OutsideTemp", temperature),
    el(`<div class="stat wide"></div>`, el(`<span class="mono dim"></span>`, t("tires.title")), el(`<div class="tires"></div>`, ...tires),
      el(`<span class="dim"></span>`, number(r, "TpmsRecommendedFront") != null ? t("tires.recommended", { front: tire("TpmsRecommendedFront"), rear: tire("TpmsRecommendedRear") }) : "")),
    stat(t("readings.software"), typeof r.Version === "string" && r.Version ? r.Version : t("common.noData"), "", true),
  );
}

export async function renderCar() {
  $("count").textContent = t("tabs.car");
  $("totals").textContent = t("common.loading");
  let car;
  try { car = await getJSON("api/car"); } catch (err) { $("totals").textContent = t("common.loadFailed"); return; }
  if (state.tab !== "car") return;
  $("totals").textContent = car.at ? t("readings.asOf", { when: dayTime(car.at) }) : t("readings.none");
  $("list").replaceChildren(...[climateControl(), bodyControl(), updateControl(car.readings), readings(car)].filter(Boolean));
}
