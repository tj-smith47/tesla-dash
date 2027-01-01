import { $, ask, getJSON, json, page, reason, SHARED, state } from "./core.js";
import { offerClimate } from "./command.js";
import { title } from "./drives.js";
import { t } from "./lang.js";
import { drop, flyTo, map, ring } from "./map.js";
import { closePlayer } from "./playback.js";
import { el, empty, inParts, say } from "./ui.js";
import { dayLabel, dots, duration, money, time } from "./units.js";

export async function openPlace(spot) {
  // A shared view has no place pages: it only moves the map.
  if (SHARED) return flyTo(spot, 14);
  closePlayer();
  closeResults();
  state.place = { ...spot };
  $("feed-view").hidden = true;
  $("place-view").hidden = false;
  $("name-form").hidden = true;
  say($("send-status"), "");
  $("side").setAttribute("data-open", "");
  renderPlace();
  ring.setLngLat([spot.lon, spot.lat]).addTo(map);
  flyTo(spot, 14);
  $("visits").replaceChildren(empty(t("place.loadingVisits")));
  const at = new URLSearchParams({ lat: spot.lat, lon: spot.lon });
  const current = () => state.place?.lat === spot.lat && state.place?.lon === spot.lon;
  // What the feed calls a spot may be the car's navigation name; only the
  // server knows whether the spot is a saved place and whether it alerts.
  getJSON("api/reverse?" + at).then((e) => {
    if (!current()) return;
    const p = state.place;
    Object.assign(p, { name: e.name || p.name || "", address: p.address || e.address, saved: !!e.name, alert: e.alert, home: e.home, id: e.id });
    renderPlace();
  }).catch(() => {});
  try {
    const visits = await getJSON("api/visits?" + at);
    if (current()) renderVisits(visits);
  } catch (err) {
    $("visits").replaceChildren(empty(t("place.visitsFailed")));
  }
}

function renderPlace() {
  const p = state.place;
  $("place-name").textContent = title(p);
  $("place-address").textContent = p.address && title(p) !== p.address ? p.address : p.detail || "";
  // What kind of business, and how to reach it, when the search knew.
  const contact = $("place-contact");
  contact.replaceChildren();
  if (p.category) contact.append(p.category);
  if (p.phone) {
    const a = el(`<a></a>`, p.phone);
    a.href = "tel:" + p.phone.replace(/[^+\d]/g, "");
    contact.append(a);
  }
  // The address comes from public data, so only a web link is followed.
  if (/^https?:\/\//i.test(p.website || "")) {
    const a = el(`<a target="_blank" rel="noopener noreferrer"></a>`, t("place.website"));
    a.href = p.website;
    contact.append(a);
  }
  contact.hidden = !contact.childNodes.length;
  $("name-place").textContent = p.saved ? t("place.rename") : t("place.name");
  // Alerts hang on a saved place, so an unnamed spot has to be named first.
  $("alert").hidden = !p.saved;
  $("alert").setAttribute("aria-pressed", !!p.alert);
  $("alert").textContent = p.alert ? t("place.alertsOn") : t("place.alertsOff");
  $("alert").title = t("place.alertsHint");
  $("home").hidden = $("forget").hidden = $("price-row").hidden = !p.saved;
  $("place-price").value = (state.places.find((x) => x.id === p.id) || {}).price ?? "";
  $("home").setAttribute("aria-pressed", !!p.home);
  $("home").textContent = p.home ? t("place.home") : t("place.setHome");
  $("home").title = t("place.homeHint");
  $("forget").title = t("place.forgetHint");
}

function renderVisits(visits) {
  $("visits-title").textContent = visits.length ? t("count.visits", { n: visits.length }) : t("place.visits");
  if (!visits.length) return $("visits").replaceChildren(empty(t("place.noVisits")));
  const visit = (v) => {
    const a = v.arrive, l = v.leave;
    const when = a && l ? time(a) + " – " + time(l) + " · " + duration((new Date(l) - new Date(a)) / 1000) : a ? t("place.stillHere", { time: time(a) }) : t("place.left", { time: time(l) });
    return el(`<div class="visit"></div>`, el(`<b></b>`, dayLabel(a || l) + " · " + when), el(`<span></span>`, dots(v.from && t("place.from", { place: title(v.from) }), v.to && t("place.thenTo", { place: title(v.to) }))));
  };
  $("visits").replaceChildren();
  inParts($("visits"), function* () { for (const v of visits) { $("visits").append(visit(v)); yield; } }());
}

export function closePlace() {
  state.place = null;
  ring.remove();
  drop.remove();
  $("place-view").hidden = true;
  $("feed-view").hidden = false;
}
$("back").addEventListener("click", closePlace);
$("place-close").addEventListener("click", closePlace);

// Closes the result list and, unless the search is to stay open for more
// typing, the search that fills a phone's screen.
export function closeResults(stay = false) {
  $("results").hidden = true;
  $("q").setAttribute("aria-expanded", "false");
  if (!stay) $("q").closest(".search-wrap").classList.remove("searching");
}

// --- saved places -----------------------------------------------------------

async function refreshPlaces() { state.places = await getJSON("api/places"); }
// A shared link has no saved places to show.
if (!SHARED) refreshPlaces().catch(() => {});
// Saves the shown place with some of its settings changed.
async function savePlace(change) {
  const p = state.place, { name, lat, lon, alert, home } = { ...p, ...change };
  await getJSON("api/places", json("POST", { name, lat, lon, alert: !!alert, home: !!home }));
  Object.assign(p, change);
}

function askName(name) {
  $("name-form").hidden = false;
  $("place-input").value = name;
  $("place-input").focus();
}
$("name-here").addEventListener("click", async () => {
  const now = state.now;
  await openPlace({ name: "", address: now.address, lat: now.lat, lon: now.lon, saved: false });
  askName(now.suggest === "Work" ? now.name : "");
});
$("name-place").addEventListener("click", () => {
  askName(state.place.name || "");
  $("place-input").select();
});
$("name-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  const name = $("place-input").value.trim();
  if (!name) return;
  try {
    await savePlace({ name });
  } catch (err) {
    $("place-input").setCustomValidity(t("common.saveFailed"));
    return $("place-input").reportValidity();
  }
  state.place.saved = true;
  refreshPlaces().catch(() => {});
  $("name-form").hidden = true;
  renderPlace();
  page.load(true);
  page.refreshNow();
});
$("home").addEventListener("click", async () => {
  try { await savePlace({ home: !state.place.home }); } catch (err) { return say($("send-status"), t("place.homeFailed"), true); }
  renderPlace();
  page.load(true);
});
$("alert").addEventListener("click", async () => {
  try { await savePlace({ alert: !state.place.alert }); } catch (err) { return say($("send-status"), t("place.alertsFailed"), true); }
  renderPlace();
});
$("forget").addEventListener("click", async () => {
  const p = state.place;
  try { await ask("api/places/" + p.id, { method: "DELETE" }); } catch (err) { return say($("send-status"), t("place.forgetFailed"), true); }
  Object.assign(p, { name: "", saved: false, alert: false, home: false, id: 0 });
  renderPlace();
  refreshPlaces().catch(() => {});
  page.load(true);
  page.refreshNow();
});
// What a kWh costs at a saved place; empty goes back to the everyday price.
$("place-price").addEventListener("change", async () => {
  const p = state.place, v = $("place-price").value, status = $("send-status");
  if (!p || !p.id) return;
  try {
    await getJSON("api/places/" + p.id + "/price", json("PUT", { price: v === "" ? null : +v }));
    say(status, v === "" ? t("place.usesEveryday") : t("place.costs", { price: money(+v) }));
    await refreshPlaces();
  } catch (err) {
    say(status, t("place.priceFailed"), true);
  }
});

// The car searches for the text it is sent and shows what it finds, so a
// street address goes along, alone or after a business's name; the car then
// shows the business where a bare position shows as coordinates. Text with
// no house number could match anywhere, so that place is sent by its
// position alone.
export function streetAddress(p) { return /(^|,\s*)\d+\s+\S/.test(p.address || "") ? p.address : ""; }
$("send").addEventListener("click", async () => {
  const p = state.place, status = $("send-status");
  $("send").disabled = true;
  say(status, t("common.sending"));
  try {
    await ask("api/send", json("POST", { lat: p.lat, lon: p.lon, address: streetAddress(p) }));
    say(status, t("place.sent"));
    offerClimate(status, status.textContent);
  } catch (err) {
    say(status, reason(err), true);
  }
  $("send").disabled = false;
});

// --- dropping a pin -------------------------------------------------------

function dropPin(lngLat) {
  if (SHARED || state.picking) return;
  drop.setLngLat(lngLat).addTo(map);
  openPlace({ name: "", address: "", lat: lngLat.lat, lon: lngLat.lng, saved: false });
}
map.on("contextmenu", (e) => { e.preventDefault(); dropPin(e.lngLat); });
// A long press is the touch version of a right click; iOS does not send
// the context menu event for it.
let press = 0;
map.on("touchstart", (e) => {
  clearTimeout(press);
  if (e.points.length === 1) press = setTimeout(() => dropPin(e.lngLat), 550);
});
for (const ev of ["touchend", "touchcancel", "touchmove", "move"]) map.on(ev, () => clearTimeout(press));
