import { openAddStop } from "./addstop.js";
import { $, getJSON, json, reason, state, sum } from "./core.js";
import { offerClimate } from "./command.js";
import { title } from "./drives.js";
import { t } from "./lang.js";
import { drawTrip, flyTo } from "./map.js";
import { openPlace, streetAddress } from "./place.js";
import { chip, chipRow, closeSheet, el, empty, fieldLabel, iconButton, more, openSheet, pick, rowText, say, spotRow, statusLine, tabAction } from "./ui.js";
import { dots, duration, miles, percent, roadMiles, time, weekday } from "./units.js";

// What changes the plan runs one after the other: saving takes a moment, and
// the next change must not undo the last. work resolves to the new list.
let queue = Promise.resolve();
function update(work) {
  state.saving++;
  const saved = queue.then(work);
  queue = saved.catch(() => {});
  return saved.finally(() => { state.saving--; }).then((stops) => {
    if (!state.saving) { state.plan = stops; if (state.tab === "plan") drawPlan(); }
    return stops;
  });
}
// edit turns the list as the change before left it into the new one.
const savePlan = (edit) => update(async () => getJSON("api/plan", json("PUT", edit(await getJSON("api/plan")))));
const addStop = (stop) => savePlan((stops) => [...stops, stop]);
// A change to stops already listed shows at once.
function change(edit) {
  state.plan = edit(state.plan);
  const saved = savePlan(edit);
  drawPlan();
  saved.catch(async () => {
    state.plan = await getJSON("api/plan").catch(() => state.plan);
    drawPlan(t("common.saveFailed"), true);
  });
}

$("add-stop").addEventListener("click", async () => {
  const p = state.place, status = $("send-status");
  try {
    const stops = await addStop({ name: title(p), address: streetAddress(p), lat: p.lat, lon: p.lon });
    say(status, t("plan.added", { number: stops.length }));
  } catch (err) {
    say(status, t("plan.addFailed"), true);
  }
});

// The tab is two parts. The trip is drawn again with every change; the tools
// under it are kept, so what is open or half typed there stays.
const trip = el(`<div class="plan-trip"></div>`);
let tools = null;

export async function renderPlan() {
  $("count").textContent = t("plan.title");
  $("totals").textContent = t("common.loading");
  try { state.plan = await getJSON("api/plan"); } catch (err) { $("totals").textContent = t("common.loadFailed"); return; }
  if (state.tab !== "plan") return;
  tools = { leave: leaveTime(), more: moreOptions() };
  tabAction(t("plan.keep"), openSaved);
  $("list").replaceChildren(trip, el(`<div class="charge-control"></div>`, tools.more.node));
  drawPlan();
}

// The trip may have been drawn again, or left, by the time a request ends.
function note(text, bad) { const s = $("plan-status"); if (s) say(s, text, bad); }

export function drawPlan(message = "", bad) {
  if (dragging || !tools) return;
  const p = state.plan, left = p.filter((s) => !s.arrivedAt);
  $("totals").textContent = !p.length ? t("plan.noStops") : !left.length ? t("plan.finished") : t("plan.stopsLeft", { n: left.length });
  const refocus = focusIn(trip);
  const add = chip(t("plan.add"), () => openAddStop({ add: addStop, note }), "add" + (p.length ? "" : " primary"));
  add.id = "plan-add";
  trip.replaceChildren(
    // The trip reads from the top: when it leaves, then where it goes.
    p.length ? el(`<div class="charge-control plan-card"></div>`, tools.leave.node, el(`<ol class="plan-stops"></ol>`, ...p.map((s, i) => stopRow(p, s, i, left[0])))) : empty(t("plan.empty")),
    el(`<div class="plan-bar"></div>`, Object.assign(statusLine(), { id: "plan-status" }), el(`<div class="actions"></div>`, add, ...(p.length ? [startButton(p, left)] : []))),
  );
  note(message, bad);
  refocus();
  for (const part of Object.values(tools)) part.update(p, left);
  // The pins carry the numbers of the rows.
  const pins = left.map((s) => ({ ...s, n: p.indexOf(s) + 1 }));
  drawTrip(pins);
  // The drives are known once the server has the new order.
  if (left.length && !state.saving) addLegs(p, left, pins);
}

// Remembers which control has the focus and returns what gives it back once
// the controls are drawn again.
function focusIn(box) {
  const on = document.activeElement;
  if (!box.contains(on)) return () => {};
  // The departure row is moved, not drawn again, and keeps what is typed.
  if (tools.leave.node.contains(on)) return () => on.focus({ preventScroll: true });
  const id = on.closest("[data-stop]")?.dataset.stop, buttons = () => [...box.querySelectorAll(`[data-stop="${id}"] button`)], at = id ? buttons().indexOf(on) : -1;
  return () => {
    const now = buttons();
    // At either end of the list one of the two arrows is off; the other
    // takes over.
    (at >= 0 && now[at] ? (now[at].disabled ? now[3 - at] : now[at]) : $("plan-add")).focus({ preventScroll: true });
  };
}

async function sendTo(button, url, doing, done) {
  button.disabled = true;
  note(doing);
  try {
    await update(() => getJSON(url, { method: "POST" }));
    note(done);
    offerClimate($("plan-status"), t("plan.sent"));
  } catch (err) {
    drawPlan(reason(err), true);
  }
}

function startButton(p, left) {
  const current = left[0];
  const send = chip(!current ? t("plan.start") : current.sentAt ? t("plan.sendAgain") : p.some((s) => s.sentAt) ? t("plan.sendNext") : t("plan.start"),
    () => sendTo(send, "api/plan/send", t("common.sending"), t("plan.started")), "primary needs-nav");
  send.disabled = !current;
  return send;
}

// --- the stops ----------------------------------------------------------------

function stopRow(p, s, i, current) {
  const name = s.charge ? t("plan.chargeIn", { place: s.address.split(",").slice(-2).join(",").trim() || s.name }) : s.name;
  const progress = s.arrivedAt ? t("plan.reached", { time: time(s.arrivedAt) }) : s.sentAt ? t("plan.onScreen", { time: time(s.sentAt) }) : "";
  const text = rowText(name);
  if (progress) text.append(el(`<span class="dim"></span>`, progress));
  // Holds the line the drive to the stop goes on once it is known.
  if (!s.arrivedAt) text.append(el(`<span class="dim leg-line">&nbsp;</span>`));
  const go = el(`<button class="plan-go"></button>`, text);
  go.addEventListener("click", () => flyTo(s, 14));
  const n = el(`<span class="n">${i + 1}</span>`), row = el(`<li class="plan-stop${s.arrivedAt ? " reached" : ""}"></li>`, n, go);
  row.dataset.stop = s.id;
  if (s === current) row.setAttribute("aria-current", "step");
  // A charging stop is placed by the site and follows the stops around it.
  if (s.charge) {
    row.classList.add("auto");
    return row;
  }
  const mover = (kind, step, label) => {
    const b = iconButton(kind, label, () => change((stops) => moved(stops, s.id, step)));
    b.disabled = moved(p, s.id, step) === p;
    return b;
  };
  const grab = el(`<span class="grab" aria-hidden="true"><svg width="10" height="16" viewBox="0 0 10 16" fill="currentColor"><circle cx="2" cy="3" r="1.4"/><circle cx="8" cy="3" r="1.4"/><circle cx="2" cy="8" r="1.4"/><circle cx="8" cy="8" r="1.4"/><circle cx="2" cy="13" r="1.4"/><circle cx="8" cy="13" r="1.4"/></svg></span>`);
  grab.title = t("plan.drag");
  dragBy(grab, row);
  row.prepend(grab);
  row.append(el(`<span class="movers"></span>`, mover("up", -1, t("plan.earlier", { stop: s.name })), mover("down", 1, t("plan.later", { stop: s.name }))),
    iconButton("remove", t("plan.remove", { stop: s.name }), () => change((stops) => stops.filter((o) => o.id !== s.id))));
  return row;
}

// The list with one stop a place earlier or later, or the same list when it is
// already at that end. Charging stops do not count as places.
function moved(stops, id, step) {
  const from = stops.findIndex((s) => s.id === id);
  let to = from + step;
  while (stops[to]?.charge) to += step;
  if (from < 0 || !stops[to]) return stops;
  const next = [...stops];
  next.splice(to, 0, ...next.splice(from, 1));
  return next;
}

// Moves a row with the pointer that holds its handle and saves the new order
// when it lets go. Nothing is drawn again in between.
let dragging = false;
function dragBy(grab, row) {
  grab.addEventListener("pointerdown", (e) => {
    if (e.button || dragging) return;
    e.preventDefault();
    grab.setPointerCapture(e.pointerId);
    dragging = true;
    row.classList.add("dragging");
    const list = $("list"), held = e.clientY - row.getBoundingClientRect().top;
    const middle = (r) => { const b = r.getBoundingClientRect(); return b.top + b.height / 2; };
    const move = (ev) => {
      const y = ev.clientY, view = list.getBoundingClientRect();
      if (y > view.bottom - 70) list.scrollTop += 8;
      else if (y < view.top + 30) list.scrollTop -= 8;
      // The neighbors step around the row: moving the row itself would make
      // the browser let go of the pointer.
      for (let r; (r = row.nextElementSibling) && y > middle(r);) row.before(r);
      for (let r; (r = row.previousElementSibling) && y < middle(r);) row.after(r);
      [...row.parentNode.children].forEach((r, i) => { r.querySelector(".n").textContent = i + 1; });
      row.style.transform = "";
      row.style.transform = `translateY(${y - held - row.getBoundingClientRect().top}px)`;
    };
    const done = (ev) => {
      grab.removeEventListener("pointermove", move);
      dragging = false;
      const order = [...row.parentNode.children].map((r) => +r.dataset.stop);
      // A stop added elsewhere in the meantime goes last.
      const rank = (s) => { const i = order.indexOf(s.id); return i < 0 ? order.length : i; };
      const arrange = (stops) => [...stops].sort((a, b) => rank(a) - rank(b));
      row.classList.remove("dragging");
      row.style.transform = "";
      if (ev.type === "pointerup" && arrange(state.plan).some((s, i) => s !== state.plan[i])) change(arrange);
      else drawPlan();
    };
    grab.addEventListener("pointermove", move);
    grab.addEventListener("pointerup", done, { once: true });
    grab.addEventListener("pointercancel", done, { once: true });
  });
}

// The drive to each stop still ahead, from the router at home. It only
// knows the region it was built for, so a leg can be missing.
async function addLegs(p, left, pins) {
  const legs = await getJSON("api/plan/legs").catch(() => null);
  if (!legs || state.plan !== p || state.tab !== "plan") return;
  const known = left.filter((s) => legs[s.id]);
  drawTrip(pins, known.map((s) => legs[s.id].line || []));
  for (const s of known) {
    const leg = legs[s.id], line = trip.querySelector(`[data-stop="${s.id}"] .leg-line`);
    line.textContent = miles(leg.meters) + ", " + duration(leg.seconds);
    if (leg.arrive == null) continue;
    // An estimate from the car's own energy use on recent drives.
    const low = leg.arrive < 10;
    line.append(" · ", el(`<span class="part${low ? " low" : ""}"></span>`, leg.arrive < 0 ? t("plan.outOfRange") : t("plan.arrive", { battery: percent(leg.arrive) })));
    if (leg.chargeTo) line.append(" · " + t("plan.chargeTo", { battery: percent(leg.chargeTo), duration: duration(leg.chargeMinutes * 60) }));
    const warn = low ? t("plan.noCharger") : leg.stranded ? t("plan.stranded") : "";
    if (warn) line.after(el(`<span class="low"></span>`, warn));
  }
  const charging = (leg) => (leg.arrive != null && leg.chargeTo ? leg.chargeMinutes * 60 : 0);
  if (known.length) $("totals").textContent += " · " + miles(sum(known, (s) => legs[s.id].meters)) + ", " + duration(sum(known, (s) => legs[s.id].seconds + charging(legs[s.id]))) + (known.length < left.length ? " " + t("plan.legsUnknown") : "");
}

// --- when it leaves, and saved trips ------------------------------------------

const CLOCK = `<span class="n" aria-hidden="true"><svg width="12" height="12" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><circle cx="6" cy="6" r="5"/><path d="M6 3.2 V6 L8 7.2"/></svg></span>`;

// The first row of the trip: leave now, or at a set time. Half an hour
// before a set time the site turns the climate on and puts the first stop
// on the car's screen.
function leaveTime() {
  const head = el(`<div class="plan-depart-row"></div>`), node = el(`<div class="plan-depart needs-nav"></div>`, head);
  let at = null;
  const open = () => {
    const when = el(`<input type="datetime-local" id="leave-at">`), status = statusLine();
    when.setAttribute("aria-label", t("plan.leaveAt"));
    // datetime-local wants local time without a zone.
    if (at) when.value = new Date(at - at.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
    const put = (to) => getJSON("api/plan/depart", json("PUT", { at: to })).then((d) => { closeSheet(); show(d); }).catch(() => say(status, t("plan.leaveFailed"), true));
    const buttons = [chip(t("common.set"), () => { if (when.value) put(new Date(when.value).toISOString()); else when.focus(); }, "primary")];
    if (at) buttons.push(chip(t("plan.leaveNow"), () => put(null)));
    openSheet(t("plan.leaveAt"), el(`<div class="plan-leave"></div>`, when), el(`<p class="dim"></p>`, t("plan.leaveHint")), status, chipRow(buttons));
    when.focus();
  };
  const show = (d) => {
    at = d.at ? new Date(d.at) : null;
    head.replaceChildren(el(CLOCK), at ? rowText(t("plan.leaveOn", { when: weekday(at) + " " + time(at) }), t("plan.leaveSet", { time: time(at - 30 * 60000) })) : rowText(t("plan.leaveNow")), chip(at ? t("common.change") : t("plan.setTime"), open));
  };
  show({});
  getJSON("api/plan/depart").then(show).catch(() => {});
  return { node, update: () => {} };
}

// Saved trips, in a dialog: keep the one planned now, or bring one back.
function openSaved() {
  const name = el(`<input id="trip-name" maxlength="60" autocomplete="off">`), list = el(`<div></div>`), status = statusLine();
  name.placeholder = t("plan.nameHint");
  const url = (trip) => "api/plans/" + encodeURIComponent(trip);
  const load = (trip) => update(() => getJSON(url(trip) + "/load", { method: "POST" })).then(() => { closeSheet(); note(t("plan.loaded", { trip })); }).catch(() => say(status, t("common.loadFailed"), true));
  const remove = (trip) => getJSON(url(trip), { method: "DELETE" }).then((names) => { fill(names); say(status, ""); }).catch(() => say(status, t("plan.deleteFailed"), true));
  const fill = (names) => list.replaceChildren(...(names.length ? names.map((n) => {
    const row = pick(n, chip(t("plan.load"), () => load(n)));
    row.append(iconButton("remove", t("plan.deleteTrip", { trip: n }), () => remove(n)));
    return row;
  }) : [el(`<p class="dim"></p>`, t("plan.noSaved"))]));
  getJSON("api/plans").then(fill).catch(() => say(status, t("common.loadFailed"), true));
  // Enter in the name field presses the button.
  const keep = el(`<form class="plan-save"></form>`, fieldLabel(t("plan.saveTrip"), "trip-name"), name, chip(t("common.save"), () => {
    if (!name.value.trim()) return name.focus();
    getJSON("api/plans", json("POST", { name: name.value.trim() })).then((names) => { fill(names); name.value = ""; say(status, t("common.saved")); }).catch(() => say(status, t("common.saveFailed"), true));
  }, "primary"));
  keep.addEventListener("submit", (e) => e.preventDefault());
  const stops = state.plan.length;
  openSheet(t("plan.saved"), stops ? keep : el(`<p class="dim"></p>`, t("plan.saveEmpty")), el(`<div class="plan-saved"></div>`, fieldLabel(t("plan.loadTrip")), list, status));
  if (stops) name.focus();
}

function moreOptions() {
  const near = el(`<div></div>`), status = statusLine();
  const whole = chip(t("place.send"), () => { const n = state.plan.filter((s) => !s.arrivedAt).length; sendTo(whole, "api/plan/send-all", t("plan.sendingAll", { n }), t("plan.sentAll", { n })); });
  const all = pick(t("plan.sendAll"), whole), clear = pick(t("plan.clearTrip"), chip(t("plan.clear"), () => change(() => [])));
  all.title = t("plan.sendAllHint");
  all.classList.add("needs-nav");
  const stalls = chip(t("plan.check"), async () => {
    stalls.disabled = true;
    near.replaceChildren();
    say(status, t("plan.asking"));
    try {
      const sites = await getJSON("api/nearby");
      say(status, sites.length ? "" : t("plan.noStalls"));
      near.replaceChildren(...sites.map((c) => spotRow(() => openPlace({ name: "", address: c.name, lat: c.lat, lon: c.lon, saved: false }), c.name, dots(c.closed ? t("plan.closed") : c.total && t("plan.free", { free: c.available, total: c.total }), roadMiles(c.miles)))));
    } catch (err) {
      say(status, reason(err), true);
    }
    stalls.disabled = false;
  });
  const ask = el(`<div class="needs-sender"></div>`, pick(t("plan.stalls"), stalls), status, near);
  const node = more(t("plan.more"), el(`<div class="plan-more"></div>`, all, ask, clear));
  return { node, update: (p, left) => {
    all.hidden = clear.hidden = !p.length;
    whole.disabled = left.length < 2;
    // Without stops only the stalls remain, and they need the sender.
    node.classList.toggle("needs-sender", !p.length);
  } };
}
