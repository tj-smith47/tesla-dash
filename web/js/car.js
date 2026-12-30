import { $, getJSON, state } from "./core.js";
import { command, commandSwitch } from "./command.js";
import { chip, chipRow, el, fieldLabel, more, pick, segments, sliderRow, stat, stats, statusLine, switchRow } from "./ui.js";
import { U, dayTime, dots, far, percent, pressure, temperature } from "./units.js";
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
  const scale = metric ? { min: 15, max: 28, step: 0.5, value: target ?? 21, unit: "°C" } : { min: 60, max: 82, value: target == null ? 70 : Math.round(target * 9 / 5 + 32), unit: "°F" };
  const cabin = sliderRow("Cabin temperature", { id: "cabin-temp", ...scale }, async (v) => {
    const celsius = metric ? v : Math.round((v - 32) * 5 / 9 * 2) / 2;
    if (await command(status, { action: "temp", celsius }, "Temperature set to " + v + scale.unit)) state.cabinTarget = celsius;
  });
  const keep = pick("Keep climate on after leaving", segments([[0, "Off"], [1, "Keep"], [2, "Dog"], [3, "Camp"]],
    { ClimateKeeperModeStateOff: 0, ClimateKeeperModeStateOn: 1, ClimateKeeperModeStateDog: 2, ClimateKeeperModeStateParty: 3 }[r.ClimateKeeperMode],
    (level, name) => command(status, { action: "keep", level }, "Keep climate on after leaving: " + name)));
  keep.classList.add("stack");
  const box = control(
    cabin,
    toggle("Climate", state.climateOn, (on) => ({ action: on ? "climate_on" : "climate_off" })),
    more("Seats and cabin",
      seatControl(r, status),
      toggle("Steering wheel heat", number(r, "HvacSteeringWheelHeatLevel") > 0, (on) => ({ action: "wheel_heat", on })),
      toggle("Defrost", running("DefrostMode"), (on) => ({ action: "defrost", on })),
      toggle("Cabin overheat protection", running("CabinOverheatProtectionMode"), (on) => ({ action: "overheat", on })),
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
    { id: 0, name: "Driver", heat: "SeatHeaterLeft", cool: "ClimateSeatCoolingFrontLeft", front: true },
    { id: 1, name: "Passenger", heat: "SeatHeaterRight", cool: "ClimateSeatCoolingFrontRight", front: true },
    { id: 2, name: "Rear left", heat: "SeatHeaterRearLeft" },
    { id: 4, name: "Rear middle", heat: "SeatHeaterRearCenter" },
    { id: 5, name: "Rear right", heat: "SeatHeaterRearRight" },
  ];
  for (const s of seats) {
    s.mode = level(s.heat) ? "heat" : s.cool && level(s.cool) ? "cool" : "off";
    s.level = level(s.heat) || (s.cool && level(s.cool)) || 2;
  }
  const strength = ["", "Low", "Med", "High"];
  const says = (s) => ({ off: "Off", auto: "Auto", heat: "Heat · " + strength[s.level], cool: "Cool · " + strength[s.level] }[s.mode]);
  const cabin = el(`<div class="seats"><div class="seat-grid" role="radiogroup" aria-label="Seat"></div><div class="seat-edit"></div></div>`);
  const [grid, edit] = cabin.children;
  let picked = seats[0];
  const sent = (mode, seat, lvl) => (mode === "auto" ? { action: "seat_auto", seat, on: !!lvl } : { action: "seat_" + mode, seat, level: lvl });
  // Whatever the seat is doing now is switched off before the new setting,
  // since the car keeps heat, cooling and auto as separate switches.
  const apply = async (s, mode, lvl) => {
    const sends = [];
    if (s.mode !== "off" && s.mode !== mode) sends.push(sent(s.mode, s.id, 0));
    if (mode !== "off") sends.push(sent(mode, s.id, lvl));
    for (const body of sends) if (!(await command(status, body, s.name + " seat: " + says({ mode, level: lvl })))) return;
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
    const modes = segments([["off", "Off"], ["heat", "Heat"], ...(picked.front ? [["cool", "Cool"], ["auto", "Auto"]] : [])], picked.mode, (mode) => apply(picked, mode, picked.level), picked.name + " seat");
    const levels = segments([1, 2, 3].map((n) => [n, strength[n]]), picked.level, (n) => apply(picked, picked.mode, n), "Strength");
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
  const lock = switchRow("Locked", (state.car || {}).Locked !== false, async (want) => {
    if (!want && !confirm("Unlock the car?")) return;
    if (await command(status, { action: want ? "lock" : "unlock" }, want ? "Locked" : "Unlocked")) return want;
  });
  const buttons = [
    ["Open trunk", { action: "trunk", which: "rear" }, "Trunk opened", "Open the trunk?"],
    ["Open frunk", { action: "trunk", which: "front" }, "Frunk opened", "Open the frunk?"],
    ["Vent windows", { action: "windows", on: true }, "Windows vented", "Vent the windows?"],
    ["Close windows", { action: "windows", on: false }, "Windows closed"],
    ["Open charge port", { action: "port", on: true }, "Charge port opened"],
    ["Close charge port", { action: "port", on: false }, "Charge port closed"],
    ["Flash lights", { action: "flash" }, "Lights flashed"],
    ["Honk", { action: "honk" }, "Honked"],
  ].map(([label, body, done, ask]) => chip(label, () => { if (!ask || confirm(ask)) command(status, body, done); }));
  const r = state.car || {};
  const sentry = commandSwitch(status, "Sentry mode", r.SentryMode && r.SentryMode !== "SentryModeStateOff", (on) => ({ action: "sentry", on }));
  const box = control(lock, sentry, more("Controls", chipRow(buttons)), status);
  box.classList.add("needs-commands");
  return box;
}

// A downloaded update waits for the owner to say when to install it.
function updateControl(r) {
  const waiting = typeof r.SoftwareUpdateVersion === "string" ? r.SoftwareUpdateVersion.trim() : "";
  if (!waiting || waiting === r.Version) return null;
  const status = statusLine(), at = el(`<input type="time" id="install-at">`);
  // The car reports 1% installed when no install has started.
  const share = (doing, k) => r[k] > 1 && r[k] < 100 && doing + " " + percent(r[k]);
  const start = number(r, "SoftwareUpdateScheduledStartTime"), takes = number(r, "SoftwareUpdateExpectedDurationMinutes");
  const detail = dots(share("downloading", "SoftwareUpdateDownloadPercentComplete"), share("installing", "SoftwareUpdateInstallationPercentComplete"), start > Date.now() / 1000 && "installs " + dayTime(start * 1000), takes > 0 && "takes about " + Math.round(takes) + " min");
  const install = (minutes, done) => command(status, { action: "update", minutes }, done);
  const set = chip("Set", () => {
    if (!at.value) return at.focus();
    // The next time the clock reads that, today or tomorrow.
    const [h, m] = at.value.split(":").map(Number), when = new Date();
    when.setHours(h, m, 0, 0);
    if (when <= new Date()) when.setDate(when.getDate() + 1);
    install(Math.round((when - new Date()) / 60000), "Installs " + dayTime(when));
  });
  return control(
    fieldLabel("Software update"), el(`<b></b>`, waiting),
    el(`<p class="mono dim"></p>`, detail || "Ready to install. The car cannot be driven while it installs."),
    el(`<div class="plan-leave needs-commands"></div>`,
      chip("Install now", () => install(2, "Installing in two minutes"), "primary"),
      chip("Cancel", () => command(status, { action: "update_cancel" }, "Install cancelled")),
      fieldLabel("Or install at", "install-at"), at, set),
    status);
}

function readings(car) {
  const r = car.readings, drain = car.drainPerDay;
  const show = (label, key, format, note) => stat(label, number(r, key) != null ? format(r[key]) : "No data", note);
  const tire = (k) => (number(r, k) != null ? pressure(r[k]) : "No data");
  const tires = [["Front left", "Fl"], ["Front right", "Fr"], ["Rear left", "Rl"], ["Rear right", "Rr"]].map(([label, k]) => el(`<span></span>`, el(`<span class="dim"></span>`, label), el(`<span></span>`, tire("TpmsPressure" + k))));
  return stats(
    show("Battery", "BatteryLevel", percent, number(r, "ChargeLimitSoc") != null ? "charges to " + percent(r.ChargeLimitSoc) : ""),
    drain != null ? stat("Parked drain", drain.toFixed(1) + "% a day", "last 7 days") : stat("Parked drain", "Not yet known", "needs 6 parked hours"),
    show("Range", "RatedRange", far),
    show("Odometer", "Odometer", far),
    show("Cabin", "InsideTemp", temperature),
    show("Outside", "OutsideTemp", temperature),
    el(`<div class="stat wide"><span class="mono dim">Tires</span></div>`, el(`<div class="tires"></div>`, ...tires),
      el(`<span class="dim"></span>`, number(r, "TpmsRecommendedFront") != null ? "Recommended " + tire("TpmsRecommendedFront") + " front, " + tire("TpmsRecommendedRear") + " rear" : "")),
    stat("Software", typeof r.Version === "string" && r.Version ? r.Version : "No data", "", true),
  );
}

export async function renderCar() {
  $("count").textContent = "Car";
  $("totals").textContent = "Loading";
  let car;
  try { car = await getJSON("api/car"); } catch (err) { $("totals").textContent = "Could not load"; return; }
  if (state.tab !== "car") return;
  $("totals").textContent = car.at ? "As of " + dayTime(car.at) : "No readings yet";
  $("list").replaceChildren(...[climateControl(), bodyControl(), updateControl(car.readings), readings(car)].filter(Boolean));
}
