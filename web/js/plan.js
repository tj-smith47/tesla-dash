import { $, getJSON, json, reason, state, sum } from "./core.js";
import { offerClimate } from "./command.js";
import { title } from "./drives.js";
import { flyTo } from "./map.js";
import { openPlace, streetAddress } from "./place.js";
import { chip, chipRow, el, empty, fieldLabel, heading, iconButton, rowText, say, spotRow, statusLine } from "./ui.js";
import { dots, duration, miles, percent, plural, roadMiles, time } from "./units.js";

async function savePlan(stops) {
  state.plan = await getJSON("api/plan", json("PUT", stops));
  if (state.tab === "plan") drawPlan();
}
const change = (stops) => savePlan(stops).catch(() => drawPlan("Could not save", true));

$("add-stop").addEventListener("click", async () => {
  const p = state.place, status = $("send-status");
  try {
    await savePlan([...await getJSON("api/plan"), { name: title(p), address: streetAddress(p), lat: p.lat, lon: p.lon }]);
    say(status, "Added as stop " + state.plan.length + " of the trip");
  } catch (err) {
    say(status, "Could not add it to the trip", true);
  }
});

export async function renderPlan() {
  $("count").textContent = "Trip plan";
  $("totals").textContent = "Loading";
  try { state.plan = await getJSON("api/plan"); } catch (err) { $("totals").textContent = "Could not load"; return; }
  if (state.tab === "plan") drawPlan();
}

// The list may have been drawn again, or left, by the time a request ends.
function drawStatus(text) { const s = $("plan-status"); if (s) say(s, text); }

export function drawPlan(message, bad) {
  const p = state.plan, left = p.filter((s) => !s.arrivedAt);
  $("totals").textContent = !p.length ? "No stops yet" : !left.length ? "Trip finished" : plural(left.length, "stop") + " to go";
  const status = Object.assign(statusLine(), { id: "plan-status" });
  say(status, message || "", bad);
  const leave = leaveTime();
  $("list").replaceChildren(
    actions(p, left), status,
    ...(p.length ? [leave] : []),
    ...p.map((s, i) => stopRow(p, s, i, left[0])),
    heading("Saved trips"), savedTrips(p),
    ...(p.length ? [] : [empty("Search a place or drop a pin, then choose Add to trip. The first stop goes to the car when you start; each next one is sent when the car parks at the stop before it.")]),
  );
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
      offerClimate($("plan-status"), "Sent.");
    } catch (err) {
      drawPlan(reason(err), true);
    }
  };
  const send = chip(!current ? "Start trip" : current.sentAt ? "Send again" : p.some((s) => s.sentAt) ? "Send next stop" : "Start trip",
    () => sendTo(send, "api/plan/send", "Sending to the car", "Sent. Each next stop goes to the car when it parks at the one before."), "primary needs-nav");
  const whole = chip("Send whole trip",
    () => sendTo(whole, "api/plan/send-all", "Sending " + left.length + " stops to the car", "Sent all " + left.length + " stops. If the car shows only one, the rest still follow as it parks."), "needs-nav");
  const clear = chip("Clear", () => change([]));
  send.disabled = !current;
  whole.disabled = left.length < 2;
  whole.title = "Send every stop to the car at once, in order";
  clear.disabled = !p.length;
  return chipRow([send, whole, chip("Free stalls near the car", freeStalls, "needs-sender"), clear]);
}

async function freeStalls() {
  drawStatus("Asking Tesla. A sleeping car is woken first, which can take half a minute.");
  try {
    const sites = await getJSON("api/nearby");
    document.querySelectorAll(".near").forEach((n) => n.remove());
    drawStatus(sites.length ? "" : "Tesla lists no Superchargers near the car");
    for (const c of sites) {
      const row = spotRow(() => openPlace({ name: "", address: c.name, lat: c.lat, lon: c.lon, saved: false }), c.name, dots(c.closed ? "Closed" : c.total && c.available + " of " + c.total + " free", roadMiles(c.miles)));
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
  const put = (at) => getJSON("api/plan/depart", json("PUT", { at })).then(show).catch(() => { note.textContent = "Could not set that time. It must be in the future."; });
  const clear = chip("Clear", () => put(null));
  const show = (d) => {
    const at = d.at ? new Date(d.at) : null;
    // datetime-local wants local time without a zone.
    when.value = at ? new Date(at - at.getTimezoneOffset() * 60000).toISOString().slice(0, 16) : "";
    clear.disabled = !at;
    note.textContent = at ? "At " + time(at - 30 * 60000) + " the climate turns on and the first stop goes to the car." : "Set a time and the car is made ready 30 minutes before: climate on, first stop on its screen.";
  };
  getJSON("api/plan/depart").then(show).catch(() => {});
  return el(`<div class="plan-leave needs-nav"></div>`, fieldLabel("Leave at", "leave-at"), when, chip("Set", () => { if (when.value) put(new Date(when.value).toISOString()); else when.focus(); }), clear, note);
}

function stopRow(p, s, i, current) {
  const name = s.charge ? "Charge in " + (s.address.split(",").slice(-2).join(",").trim() || s.name) : s.name;
  const progress = s.arrivedAt ? "Reached " + time(s.arrivedAt) : s.sentAt ? "On the car's screen since " + time(s.sentAt) : s === current ? "Next" : "Waiting";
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
  const up = iconButton("up", "Move " + s.name + " earlier", () => move(i - 1)), down = iconButton("down", "Move " + s.name + " later", () => move(i + 1));
  up.disabled = i === 0;
  down.disabled = i === p.length - 1;
  row.append(up, down, iconButton("remove", "Remove " + s.name, () => change(p.filter((o) => o !== s))));
  return row;
}

// The drive to each stop still ahead, from the router at home. It only
// knows the region it was built for, so a leg can be missing.
async function addLegs(p, left) {
  const legs = await getJSON("api/plan/legs").catch(() => null);
  if (!legs || state.plan !== p || state.tab !== "plan") return;
  const known = left.filter((s) => legs[s.id]);
  for (const s of known) {
    const leg = legs[s.id], stop = $("list").querySelector(`[data-stop="${s.id}"]`), line = stop.querySelector(".mono");
    line.textContent += " · " + miles(leg.meters) + ", " + duration(leg.seconds);
    if (leg.arrive == null) continue;
    // An estimate from the car's own energy use on recent drives.
    const low = leg.arrive < 10;
    line.append(el(`<span class="${low ? "low" : ""}"></span>`, " · " + (leg.arrive < 0 ? "out of range" : "arrive about " + percent(leg.arrive))));
    if (leg.chargeTo) line.append(" · charge to " + percent(leg.chargeTo) + ", about " + duration(leg.chargeMinutes * 60));
    const warn = low ? "No Supercharger found in reach on the way here" : leg.stranded ? "You can get here, but would arrive with too little charge to reach a Supercharger" : "";
    if (warn) stop.after(el(`<div class="plan-charge"></div>`, warn));
  }
  const charging = (leg) => (leg.arrive != null && leg.chargeTo ? leg.chargeMinutes * 60 : 0);
  if (known.length) $("totals").textContent += " · " + miles(sum(known, (s) => legs[s.id].meters)) + ", " + duration(sum(known, (s) => legs[s.id].seconds + charging(legs[s.id]))) + (known.length < left.length ? " (some legs unknown)" : "");
}

function savedTrips(p) {
  const name = el(`<input maxlength="60" placeholder="Name this trip to save it" aria-label="Name for the saved trip">`);
  const saved = el(`<select aria-label="Saved trips"></select>`);
  const fill = (names) => saved.replaceChildren(new Option("Saved trips", ""), ...names.map((n) => new Option(n, n)));
  const failed = (what) => () => drawPlan("Could not " + what, true);
  const chosen = () => "api/plans/" + encodeURIComponent(saved.value);
  fill([]);
  getJSON("api/plans").then(fill).catch(() => {});
  const keep = chip("Save", () => {
    if (!name.value.trim()) return name.focus();
    getJSON("api/plans", json("POST", { name: name.value.trim() })).then((names) => { fill(names); drawStatus("Saved"); }).catch(failed("save"));
  });
  keep.disabled = !p.length;
  return el(`<div class="plan-save"></div>`, name, keep, saved,
    chip("Load", () => { if (saved.value) getJSON(chosen() + "/load", { method: "POST" }).then((stops) => { state.plan = stops; drawPlan("Loaded " + saved.value); }).catch(failed("load")); }),
    chip("Delete", () => { if (saved.value) getJSON(chosen(), { method: "DELETE" }).then(fill).catch(failed("delete")); }));
}
