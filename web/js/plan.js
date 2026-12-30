import { $, getJSON, json, reason, state, sum } from "./core.js";
import { offerClimate } from "./command.js";
import { title } from "./drives.js";
import { t } from "./lang.js";
import { drawTrip, flyTo } from "./map.js";
import { openPlace, streetAddress } from "./place.js";
import { chip, chipRow, el, empty, fieldLabel, heading, iconButton, rowText, say, spotRow, statusLine } from "./ui.js";
import { dots, duration, miles, percent, roadMiles, time } from "./units.js";

async function savePlan(stops) {
  state.plan = await getJSON("api/plan", json("PUT", stops));
  if (state.tab === "plan") drawPlan();
}
const change = (stops) => savePlan(stops).catch(() => drawPlan(t("common.saveFailed"), true));

$("add-stop").addEventListener("click", async () => {
  const p = state.place, status = $("send-status");
  try {
    await savePlan([...await getJSON("api/plan"), { name: title(p), address: streetAddress(p), lat: p.lat, lon: p.lon }]);
    say(status, t("plan.added", { number: state.plan.length }));
  } catch (err) {
    say(status, t("plan.addFailed"), true);
  }
});

export async function renderPlan() {
  $("count").textContent = t("plan.title");
  $("totals").textContent = t("common.loading");
  try { state.plan = await getJSON("api/plan"); } catch (err) { $("totals").textContent = t("common.loadFailed"); return; }
  if (state.tab === "plan") drawPlan();
}

// The list may have been drawn again, or left, by the time a request ends.
function drawStatus(text) { const s = $("plan-status"); if (s) say(s, text); }

export function drawPlan(message, bad) {
  const p = state.plan, left = p.filter((s) => !s.arrivedAt);
  $("totals").textContent = !p.length ? t("plan.noStops") : !left.length ? t("plan.finished") : t("plan.stopsLeft", { n: left.length });
  const status = Object.assign(statusLine(), { id: "plan-status" });
  say(status, message || "", bad);
  const leave = leaveTime();
  $("list").replaceChildren(
    actions(p, left), status,
    ...(p.length ? [leave] : []),
    ...p.map((s, i) => stopRow(p, s, i, left[0])),
    heading(t("plan.saved")), savedTrips(p),
    ...(p.length ? [] : [empty(t("plan.empty"))]),
  );
  drawTrip(left);
  if (left.length) addLegs(p, left);
}

function actions(p, left) {
  const current = left[0];
  const sendTo = async (button, url, doing, done) => {
    button.disabled = true;
    drawStatus(doing);
    try {
      state.plan = await getJSON(url, { method: "POST" });
      drawPlan(done);
      offerClimate($("plan-status"), t("plan.sent"));
    } catch (err) {
      drawPlan(reason(err), true);
    }
  };
  const send = chip(!current ? t("plan.start") : current.sentAt ? t("plan.sendAgain") : p.some((s) => s.sentAt) ? t("plan.sendNext") : t("plan.start"),
    () => sendTo(send, "api/plan/send", t("common.sending"), t("plan.started")), "primary needs-nav");
  const whole = chip(t("plan.sendAll"),
    () => sendTo(whole, "api/plan/send-all", t("plan.sendingAll", { n: left.length }), t("plan.sentAll", { n: left.length })), "needs-nav");
  const clear = chip(t("plan.clear"), () => change([]));
  send.disabled = !current;
  whole.disabled = left.length < 2;
  whole.title = t("plan.sendAllHint");
  clear.disabled = !p.length;
  return chipRow([send, whole, chip(t("plan.stalls"), freeStalls, "needs-sender"), clear]);
}

async function freeStalls() {
  drawStatus(t("plan.asking"));
  try {
    const sites = await getJSON("api/nearby");
    document.querySelectorAll(".near").forEach((n) => n.remove());
    drawStatus(sites.length ? "" : t("plan.noStalls"));
    for (const c of sites) {
      const row = spotRow(() => openPlace({ name: "", address: c.name, lat: c.lat, lon: c.lon, saved: false }), c.name, dots(c.closed ? t("plan.closed") : c.total && t("plan.free", { free: c.available, total: c.total }), roadMiles(c.miles)));
      row.classList.add("near");
      $("plan-status").after(row);
    }
  } catch (err) {
    drawStatus(reason(err));
  }
}

// A time to leave: half an hour before it the site turns the climate on
// and puts the first stop on the car's screen.
function leaveTime() {
  const when = el(`<input type="datetime-local" id="leave-at">`), note = el(`<p class="mono dim"></p>`);
  const put = (at) => getJSON("api/plan/depart", json("PUT", { at })).then(show).catch(() => { note.textContent = t("plan.leaveFailed"); });
  const clear = chip(t("plan.clear"), () => put(null));
  const show = (d) => {
    const at = d.at ? new Date(d.at) : null;
    // datetime-local wants local time without a zone.
    when.value = at ? new Date(at - at.getTimezoneOffset() * 60000).toISOString().slice(0, 16) : "";
    clear.disabled = !at;
    note.textContent = at ? t("plan.leaveSet", { time: time(at - 30 * 60000) }) : t("plan.leaveHint");
  };
  getJSON("api/plan/depart").then(show).catch(() => {});
  return el(`<div class="plan-leave needs-nav"></div>`, fieldLabel(t("plan.leaveAt"), "leave-at"), when, chip(t("common.set"), () => { if (when.value) put(new Date(when.value).toISOString()); else when.focus(); }), clear, note);
}

function stopRow(p, s, i, current) {
  const name = s.charge ? t("plan.chargeIn", { place: s.address.split(",").slice(-2).join(",").trim() || s.name }) : s.name;
  const progress = s.arrivedAt ? t("plan.reached", { time: time(s.arrivedAt) }) : s.sentAt ? t("plan.onScreen", { time: time(s.sentAt) }) : s === current ? t("plan.next") : t("plan.waiting");
  const text = rowText(name, progress);
  text.addEventListener("click", () => flyTo(s, 13));
  const row = el(`<div class="plan-stop${s.arrivedAt ? " reached" : ""}"><span class="n">${i + 1}</span></div>`, text);
  row.dataset.stop = s.id;
  // A charging stop is placed by the site and follows the stops around it.
  if (s.charge) {
    row.classList.add("auto");
    return row;
  }
  const move = (to) => { const next = [...p]; next.splice(to, 0, ...next.splice(i, 1)); change(next); };
  const up = iconButton("up", t("plan.earlier", { stop: s.name }), () => move(i - 1)), down = iconButton("down", t("plan.later", { stop: s.name }), () => move(i + 1));
  up.disabled = i === 0;
  down.disabled = i === p.length - 1;
  row.append(up, down, iconButton("remove", t("plan.remove", { stop: s.name }), () => change(p.filter((o) => o !== s))));
  return row;
}

// The drive to each stop still ahead, from the router at home. It only
// knows the region it was built for, so a leg can be missing.
async function addLegs(p, left) {
  const legs = await getJSON("api/plan/legs").catch(() => null);
  if (!legs || state.plan !== p || state.tab !== "plan") return;
  const known = left.filter((s) => legs[s.id]);
  drawTrip(left, known.map((s) => legs[s.id].line || []));
  for (const s of known) {
    const leg = legs[s.id], stop = $("list").querySelector(`[data-stop="${s.id}"]`), line = stop.querySelector(".mono");
    line.textContent += " · " + miles(leg.meters) + ", " + duration(leg.seconds);
    if (leg.arrive == null) continue;
    // An estimate from the car's own energy use on recent drives.
    const low = leg.arrive < 10;
    line.append(el(`<span class="${low ? "low" : ""}"></span>`, " · " + (leg.arrive < 0 ? t("plan.outOfRange") : t("plan.arrive", { battery: percent(leg.arrive) }))));
    if (leg.chargeTo) line.append(" · " + t("plan.chargeTo", { battery: percent(leg.chargeTo), duration: duration(leg.chargeMinutes * 60) }));
    const warn = low ? t("plan.noCharger") : leg.stranded ? t("plan.stranded") : "";
    if (warn) stop.after(el(`<div class="plan-charge"></div>`, warn));
  }
  const charging = (leg) => (leg.arrive != null && leg.chargeTo ? leg.chargeMinutes * 60 : 0);
  if (known.length) $("totals").textContent += " · " + miles(sum(known, (s) => legs[s.id].meters)) + ", " + duration(sum(known, (s) => legs[s.id].seconds + charging(legs[s.id]))) + (known.length < left.length ? " " + t("plan.legsUnknown") : "");
}

function savedTrips(p) {
  const name = el(`<input maxlength="60" >`);
  name.placeholder = t("plan.nameHint");
  name.setAttribute("aria-label", t("plan.nameLabel"));
  const saved = el(`<select></select>`);
  saved.setAttribute("aria-label", t("plan.saved"));
  const fill = (names) => saved.replaceChildren(new Option(t("plan.saved"), ""), ...names.map((n) => new Option(n, n)));
  const failed = (text) => () => drawPlan(text, true);
  const chosen = () => "api/plans/" + encodeURIComponent(saved.value);
  fill([]);
  getJSON("api/plans").then(fill).catch(() => {});
  const keep = chip(t("common.save"), () => {
    if (!name.value.trim()) return name.focus();
    getJSON("api/plans", json("POST", { name: name.value.trim() })).then((names) => { fill(names); drawStatus(t("common.saved")); }).catch(failed(t("common.saveFailed")));
  });
  keep.disabled = !p.length;
  return el(`<div class="plan-save"></div>`, name, keep, saved,
    chip(t("plan.load"), () => { if (saved.value) getJSON(chosen() + "/load", { method: "POST" }).then((stops) => { state.plan = stops; drawPlan(t("plan.loaded", { trip: saved.value })); }).catch(failed(t("common.loadFailed"))); }),
    chip(t("common.delete"), () => { if (saved.value) getJSON(chosen(), { method: "DELETE" }).then(fill).catch(failed(t("plan.deleteFailed"))); }));
}
