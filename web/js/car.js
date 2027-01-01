import { $, getJSON, page, reason, state } from "./core.js";
import { command, commandSwitch, commandToggle } from "./command.js";
import { t } from "./lang.js";
import { schedules } from "./schedules.js";
import { chip, chipRow, el, empty, fieldLabel, heading, inputRow, more, moreFrom, openSheet, pick, row, say, segments, sliderRow, stat, stats, statusLine, switchRow, tabAction } from "./ui.js";
import { U, dayTime, dots, duration, far, fast, km, kwh, percent, pressure, temperature } from "./units.js";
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
    schedules("precondition", t("schedule.climate")),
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

const WINDOWS = ["FdWindow", "FpWindow", "RdWindow", "RpWindow"];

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
    [t("body.flash"), { action: "flash" }, t("body.flashed")],
    [t("body.honk"), { action: "honk" }, t("body.honked")],
  ].map(([label, body, done, ask]) => chip(label, () => { if (!ask || confirm(ask)) command(status, body, done); }));
  buttons.splice(2, 0, commandToggle(status, (r) => WINDOWS.some((k) => r[k] && r[k] !== "WindowStateClosed"),
    [t("body.ventWindows"), { action: "windows", on: true }, t("body.windowsVented"), t("body.askVent")], [t("body.closeWindows"), { action: "windows", on: false }, t("body.windowsClosed")]));
  const r = state.car || {};
  buttons.push(chip(t("remote.start"), () => { if (confirm(t("remote.ask"))) command(status, { action: "remote_start" }, t("remote.started")); }));
  if (r.HomelinkNearby === true) {
    buttons.push(chip(t("homelink.trigger"), () => {
      const { lat, lon } = state.now || {};
      if (confirm(t("homelink.ask"))) command(status, { action: "homelink", lat, lon }, t("homelink.done"));
    }));
  }
  const sentry = commandSwitch(status, t("sentry.mode"), r.SentryMode && r.SentryMode !== "SentryModeStateOff", (on) => ({ action: "sentry", on }));
  const box = control(lock, sentry, more(t("body.title"), chipRow(buttons), media(r, status),
    commandSwitch(status, t("guest.title"), r.GuestModeEnabled === true, (on) => ({ action: "guest", on })),
    // The car does not stream whether this one runs, so it starts as off.
    commandSwitch(status, t("bioweapon.title"), false, (on) => ({ action: "bioweapon", on })),
    nameControl(status),
    // Its switches share a PIN typed once, so they open together.
    pick(t("pin.title"), chip(t("common.change"), () => { const note = statusLine(); openSheet(t("pin.title"), ...pinControls(r, note), note); }))), status);
  box.classList.add("needs-commands");
  return box;
}

function media(r, status) {
  const volume = number(r, "MediaAudioVolume");
  const playing = dots(r.MediaNowPlayingTitle, r.MediaNowPlayingArtist, volume != null && t("media.volume", { level: Math.round(volume * 10) / 10 }));
  const buttons = [["previous", t("media.previous")], ["toggle", r.MediaPlaybackStatus === "MediaStatusPlaying" ? t("player.pause") : t("common.play")], ["next", t("media.next")], ["down", t("media.quieter")], ["up", t("media.louder")]]
    .map(([which, label]) => chip(label, () => command(status, { action: "media", which }, label)));
  return el(`<div></div>`, fieldLabel(dots(t("media.title"), playing)), chipRow(buttons));
}

function nameControl(status) {
  const input = Object.assign(el(`<input id="car-name" maxlength="50" autocomplete="off">`), { value: (state.now && state.now.car) || "" });
  const set = async () => {
    const name = input.value.trim();
    if (!name) return input.focus();
    if (await command(status, { name }, t("name.set", { name }), "api/name")) page.refreshNow();
  };
  return el(`<div class="plan-leave"></div>`, fieldLabel(t("name.title"), "car-name"), input, chip(t("common.set"), set));
}

// What limits driving. Each takes its PIN along, typed once above them.
function pinControls(r, status) {
  const typed = inputRow(t("pin.label"), { id: "car-pin", type: "password", inputMode: "numeric", maxLength: 4, autocomplete: "off" }, async () => {}), input = typed.querySelector("input");
  const withPin = (action, on) => {
    if (/^[0-9]{4}$/.test(input.value)) return { action, on, pin: input.value };
    say(status, t("pin.missing"), true);
    input.focus();
  };
  // Tesla takes the limit in miles an hour, from 50 to 90.
  const metric = km(), scale = metric ? { min: 81, max: 144, value: 113, format: (v) => fast(v / 1.609344) } : { min: 50, max: 90, value: 70, format: fast };
  return [
    empty(t("pin.note")), typed,
    commandSwitch(status, t("valet.title"), r.ValetModeEnabled === true, (on) => (on ? withPin("valet", on) : { action: "valet", on })),
    commandSwitch(status, t("pin.drive"), r.PinToDriveEnabled === true, (on) => {
      const body = withPin("pin_to_drive", on);
      if (body && (on || confirm(t("pin.askOff")))) return body;
    }),
    commandSwitch(status, t("speed.title"), r.SpeedLimitMode === true, (on) => withPin("speed_limit", on)),
    sliderRow(t("speed.limit"), scale, (v) => command(status, { action: "speed_limit_set", mph: metric ? Math.round(v / 1.609344 * 100) / 100 : v }, t("speed.set", { speed: scale.format(v) }))),
  ];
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

// The readings, each with the part of the car it belongs to. One the car has
// not given is left out, and an odd one out takes the whole width.
function grid(cards) {
  cards = cards.filter(Boolean);
  if (cards.length % 2) cards[cards.length - 1].classList.add("wide");
  return cards.length ? stats(...cards) : null;
}
const shown = (r, label, key, format, note) => stat(label, number(r, key) != null ? format(r[key]) : t("common.noData"), note);
const given = (r, label, key, format, note) => number(r, key) != null && stat(label, format(r[key]), note);

function temperatures(r) {
  return grid([shown(r, t("readings.cabin"), "InsideTemp", temperature), shown(r, t("readings.outside"), "OutsideTemp", temperature)]);
}

function battery(car) {
  const r = car.readings, drain = car.drainPerDay, n = (k) => number(r, k);
  const low = n("ModuleTempMin"), high = n("ModuleTempMax");
  let pack = null;
  if (low != null && high != null) {
    const from = temperature(low), to = temperature(high);
    pack = stat(t("readings.pack"), from === to ? to : from.replace(/°.$/, "") + "–" + to, r.BatteryHeaterOn === true ? t("readings.heater") : "");
  }
  return grid([
    shown(r, t("readings.battery"), "BatteryLevel", (v) => percent(v), n("ChargeLimitSoc") != null ? t("readings.chargesTo", { limit: percent(r.ChargeLimitSoc) }) : ""),
    shown(r, t("readings.range"), "RatedRange", far),
    r.DetailedChargeState === "DetailedChargeStateCharging" && n("ChargerVoltage") != null && n("ChargeAmps") != null && stat(t("readings.charger"), Math.round(r.ChargerVoltage) + " V · " + Math.round(r.ChargeAmps) + " A"),
    drain != null ? stat(t("readings.drain"), t("readings.perDay", { share: percent(drain, true) }), t("readings.lastWeek")) : stat(t("readings.drain"), t("readings.unknown"), t("readings.needsHours")),
    pack,
    given(r, t("readings.lifetime"), "LifetimeEnergyUsed", kwh),
  ]);
}

function tires(r) {
  const tire = (k) => (number(r, k) != null ? pressure(r[k]) : t("common.noData"));
  const each = [[t("tires.frontLeft"), "Fl"], [t("tires.frontRight"), "Fr"], [t("tires.rearLeft"), "Rl"], [t("tires.rearRight"), "Rr"]].map(([label, k]) => el(`<span></span>`, el(`<span class="dim"></span>`, label), el(`<span></span>`, tire("TpmsPressure" + k))));
  return stats(el(`<div class="stat wide"></div>`, el(`<div class="tires"></div>`, ...each),
    el(`<span class="dim"></span>`, number(r, "TpmsRecommendedFront") != null ? t("tires.recommended", { front: tire("TpmsRecommendedFront"), rear: tire("TpmsRecommendedRear") }) : "")));
}

function vehicle(r) {
  return grid([
    shown(r, t("readings.odometer"), "Odometer", far),
    given(r, t("readings.motor"), "DiStatorTempR", temperature),
    state.now && state.now.driving && state.now.dest && state.now.delay != null && stat(t("readings.traffic"), duration(state.now.delay * 60)),
    stat(t("readings.software"), typeof r.Version === "string" && r.Version ? r.Version : t("common.noData")),
  ]);
}

// Which doors and windows are open and who is buckled in, as short pairs.
function openings(r) {
  const block = (title, pairs) => el(`<div class="stat wide"></div>`, el(`<span class="mono dim"></span>`, title), el(`<div class="tires"></div>`, ...pairs.map(([label, value, open]) =>
    el(`<span></span>`, el(`<span class="dim"></span>`, label), el(`<span${open ? ` class="low"` : ""}></span>`, value || "–")))));
  const sides = [t("openings.driver"), t("openings.passenger"), t("openings.rearDriver"), t("openings.rearPassenger")];
  const doors = ["DriverFront", "PassengerFront", "DriverRear", "PassengerRear", "TrunkFront", "TrunkRear"], windows = WINDOWS;
  const window = { WindowStateClosed: t("openings.closed"), WindowStatePartiallyOpen: t("openings.partly"), WindowStateOpened: t("openings.open") };
  // The driver's belt comes as yes or no, the passenger's as a named state.
  const belt = { true: t("belts.on"), false: t("belts.off"), BuckleStatusLatched: t("belts.on"), BuckleStatusUnlatched: t("belts.off"), BuckleStatusFaulted: t("belts.fault") };
  const blocks = [];
  if (r.DoorState) blocks.push(block(t("vitals.doors"), [...sides, t("openings.frunk"), t("openings.trunk")].map((label, i) => [label, r.DoorState[doors[i]] ? t("openings.open") : t("openings.closed"), r.DoorState[doors[i]]])));
  if (windows.some((k) => r[k])) blocks.push(block(t("openings.windows"), sides.map((label, i) => [label, window[r[windows[i]]], r[windows[i]] === "WindowStateOpened" || r[windows[i]] === "WindowStatePartiallyOpen"])));
  if (r.DriverSeatBelt != null || r.PassengerSeatBelt != null || r.DriverSeatOccupied != null) {
    blocks.push(block(t("openings.seats"), [
      [t("belts.driver"), belt[r.DriverSeatBelt]], [t("belts.passenger"), belt[r.PassengerSeatBelt]],
      [t("seat.driver"), typeof r.DriverSeatOccupied === "boolean" && (r.DriverSeatOccupied ? t("openings.occupied") : t("openings.empty"))]]));
  }
  return blocks.length ? stats(...blocks) : null;
}

// Text that Tesla wrote, over as many lines as it needs.
const said = (title, ...notes) => el(`<div class="visit"></div>`, el(`<b></b>`, title), ...notes.filter(Boolean).map((n) => el(`<span></span>`, n)));
const orNone = (rows, none) => (rows.length ? rows : [empty(none)]);

// Who may drive the car. Tesla lists the people it is shared with; the owner
// is put first.
function drivers() {
  const box = control(moreFrom(t("drivers.title"), async () => orNone((await getJSON("api/drivers")).map((d) => {
    const line = row(d.name || t("drivers.you"), dots(d.owner && t("drivers.owner"), d.keys > 0 && t("drivers.keys", { n: d.keys })));
    return line;
  }), t("drivers.none"))));
  box.classList.add("needs-sender");
  return box;
}

// What the car has warned about lately, asked for when it is opened.
async function openAlerts() {
  openSheet(t("alerts.title"), empty(t("common.loading")));
  let rows;
  try {
    rows = orNone((await getJSON("api/alerts")).map((a) => said(a.title, a.advice, a.at && dayTime(a.at))), t("alerts.none"));
  } catch (err) {
    rows = [empty(reason(err))];
  }
  openSheet(t("alerts.title"), ...rows);
}

// Whether the car is in for service. Tesla charges for each answer, so one
// stands for ten minutes.
let service = null, serviceAsked = 0;
async function showService(r) {
  if (Date.now() - serviceAsked > 600000) {
    serviceAsked = Date.now();
    service = !state.can?.sender ? { in: false, details: [] } : getJSON("api/service").catch(() => ({ in: false, details: [] }));
  }
  const s = await service;
  if (state.tab === "car" && (s.in || r.ServiceMode === true) && !document.querySelector(".in-service")) {
    const line = said(t("service.in"), ...s.details);
    line.classList.add("in-service");
    $("list").prepend(line);
  }
}

export async function renderCar() {
  $("count").textContent = t("tabs.car");
  $("totals").textContent = t("common.loading");
  let car;
  try { car = await getJSON("api/car"); } catch (err) { $("totals").textContent = t("common.loadFailed"); return; }
  if (state.tab !== "car") return;
  $("totals").textContent = car.at ? t("readings.asOf", { when: dayTime(car.at) }) : t("readings.none");
  const r = state.car = car.readings;
  tabAction(t("alerts.title"), openAlerts, "needs-sender");
  // Each part of the car has its readings and its controls together.
  const part = (title, ...nodes) => [heading(title), ...nodes];
  $("list").replaceChildren(...[
    ...part(t("climate.title"), temperatures(r), climateControl()),
    ...part(t("readings.battery"), battery(car)),
    ...part(t("group.access"), bodyControl(), openings(r), drivers()),
    ...part(t("tires.title"), tires(r)),
    ...part(t("group.vehicle"), vehicle(r), updateControl(r)),
  ].filter(Boolean));
  // A part whose controls this login may not use, and that has no readings,
  // would be a heading over nothing.
  let title = null, filled = true;
  for (const node of [...$("list").children, null]) {
    if (node && !node.classList.contains("section")) { filled ||= node.offsetParent !== null; continue; }
    if (title) title.hidden = !filled;
    [title, filled] = [node, false];
  }
  showService(r);
}
