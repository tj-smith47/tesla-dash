import { $, call, getJSON, json, SHARED, state } from "./core.js";
import { T, THEMES, customTheme, paint, swatches, themeName } from "./theme.js";
import { chip, chipRow, el, empty, heading, inputRow, more, pick, rowButton, selectRow, statusLine, switchRow } from "./ui.js";
import { dayTime } from "./units.js";

const put = (url, v) => getJSON(url, json("PUT", v));
// A change that redraws the page is applied when the dialog closes.
let dirty = false;

function connections(setup, can) {
  const line = (label, value, good) => pick(label, el(`<span class="mono ${good ? "ok" : "dim"}"></span>`, value));
  const link = (label, on, yes = "connected", no = "not set up") => line(label, on ? yes : no, on);
  const allowed = [can.nav && "navigation", can.commands && "commands", can.charging && "charging"].filter(Boolean).join(", ");
  return [
    line("Readings from the car", setup.lastReading ? "last " + dayTime(setup.lastReading) : "nothing yet", setup.lastReading),
    link("Controls", can.sender, allowed || "none allowed", "read-only"),
    link("Addresses and search", setup.geocoder),
    link("Businesses", setup.businesses, "loaded", "not loaded"),
    link("Routes", setup.router),
    link("Notifications", setup.alerts),
    empty("Each of these is switched on where the site is installed. The README lists the setting for each one."),
  ];
}

function homeSearch(setup) {
  const form = el(`<form class="name-form"><label class="sr" for="home-find">Home address</label><input id="home-find" placeholder="Home address" autocomplete="street-address"><button>Search</button></form>`);
  const hits = el(`<div class="list"></div>`), status = statusLine();
  const save = async (h) => {
    try {
      await getJSON("api/places", json("POST", { name: "Home", lat: h.lat, lon: h.lon, alert: false, home: true }));
      hits.replaceChildren();
      status.textContent = "Home is " + h.name;
      dirty = true;
    } catch (err) { status.textContent = "Could not save"; }
  };
  form.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    status.textContent = "Searching";
    const found = await getJSON("api/search?" + new URLSearchParams({ q: form.querySelector("input").value })).catch(() => []);
    status.textContent = found.length ? "" : setup.geocoder ? "No address found" : "Address search is not set up";
    hits.replaceChildren(...found.slice(0, 5).map((h) => rowButton(() => save(h), h.name, h.detail || "")));
  });
  return el(`<div></div>`, empty("Trips are counted from home to home. Search for your address, or skip this and hold a spot on the map later."), form, hits, status);
}

function units(prefs) {
  const save = (key) => (v) => put("api/prefs", { [key]: v }).then(() => { dirty = true; });
  const choice = (label, key, options) => selectRow(label, options, prefs[key] || options[0][0], (v) => save(key)(v).catch(() => {}), "set-" + key);
  const amount = (label, key, placeholder, attrs) => inputRow(label, { ...attrs, id: "set-" + key, placeholder, value: prefs[key] || "" }, save(key));
  const price = { type: "number", min: 0, step: 0.01 };
  return [
    choice("Distance", "distance", [["mi", "Miles"], ["km", "Kilometers"]]),
    choice("Temperature", "temperature", [["F", "Fahrenheit"], ["C", "Celsius"]]),
    choice("Tire pressure", "pressure", [["psi", "psi"], ["bar", "bar"], ["kPa", "kPa"]]),
    amount("Currency symbol", "currency", "$", { maxLength: 4, size: 5 }),
    amount("Price of a kWh", "price", "0.12", price),
    amount("Price at fast chargers", "priceFast", "same", price),
    empty("Charging sessions are costed at these prices. A saved place can have its own price, set on the place's page."),
  ];
}

const COLORS = { bg: "Background", panel: "Panels", row: "Rows", line: "Borders", text: "Text", dim: "Quiet text", accent: "Accent", live: "Live", ink: "Text on accent", warn: "Cautions" };
function theme() {
  let picked = localStorage.getItem("theme") || themeName;
  const status = statusLine(), choices = el(`<div class="themes" role="radiogroup" aria-label="Theme"></div>`), inputs = {};
  const chosen = () => customTheme(Object.fromEntries(Object.keys(COLORS).map((k) => [k, inputs[k].value])));
  const colors = el(`<div class="colors"></div>`, ...Object.entries(COLORS).map(([k, label]) => {
    const input = inputs[k] = el(`<input type="color" data-key="${k}">`);
    input.value = T[k];
    input.addEventListener("input", () => paint(chosen()));
    return el(`<label></label>`, input, el(`<span></span>`, label));
  }));
  const draw = () => choices.replaceChildren(...swatches(picked, (key, t) => {
    localStorage.setItem("theme", picked = key);
    paint(t);
    for (const k of Object.keys(COLORS)) inputs[k].value = t[k];
    dirty = true;
    draw();
  }));
  draw();
  const keep = chip("Save as my theme", async () => {
    const { name, light, ...own } = chosen(), text = JSON.stringify(own);
    try { await put("api/prefs", { themeCustom: text }); } catch (err) { status.textContent = "Could not save"; return; }
    THEMES.custom = { ...own, name, light };
    localStorage.setItem("theme.custom", text);
    localStorage.setItem("theme", picked = "custom");
    dirty = true;
    draw();
    status.textContent = "Saved. The map takes the new colors when this closes.";
  }, "primary");
  const everywhere = chip("Use on every device", () => put("api/prefs", { theme: picked }).then(() => { status.textContent = THEMES[picked].name + " is the theme for devices that have not picked their own"; }).catch(() => { status.textContent = "Could not save"; }));
  return [choices, more("Customize the colors", colors, chipRow([keep])), chipRow([everywhere]), status];
}

function notifications(setup, on) {
  const names = { alertSentry: "The alarm goes off", alertUnlocked: "Left unlocked away from home", alertUnplugged: "At home in the evening, not plugged in", alertUpdate: "A software update is ready", alertLowTire: "A tire is low" };
  return [
    ...Object.entries(names).map(([key, label]) => switchRow(label, on[key], (want) => put("api/settings", { [key]: want }).then((s) => !!s[key]).catch(() => {}))),
    empty(setup.alerts ? "Arrivals and departures are switched on per place, from the place's page." : "Notifications are not connected yet: nothing is sent until the site is given a webhook to call."),
  ];
}

function backup(wizard) {
  const status = statusLine(), pickFile = el(`<input type="file" class="sr" accept=".gz,.ndjson,.csv">`);
  pickFile.addEventListener("change", async () => {
    const file = pickFile.files[0];
    if (!file) return;
    status.textContent = "Bringing in " + file.name;
    try {
      const res = await call("api/backup", { method: "POST", body: file }), text = await res.text();
      status.textContent = res.ok ? text : "Could not bring it in: " + text;
      dirty = dirty || res.ok;
    } catch (err) { status.textContent = "Could not bring it in"; }
    pickFile.value = "";
  });
  const bring = el(`<label class="chip export">Bring in a file</label>`, pickFile);
  // A new installation has nothing to download yet, only history to bring.
  if (wizard) return el(`<div></div>`, empty("Coming from another installation, TeslaFi or TeslaMate? Bring that history in: a backup made by this site, a TeslaFi export, or TeslaMate's positions table as CSV. Otherwise skip this; it stays available in Settings."), chipRow([bring]), status);
  return el(`<div></div>`,
    chipRow([el(`<a class="chip export" href="api/backup" download>Download a backup</a>`), bring]), status,
    empty("The backup holds every reading, place and setting, and restores into this or a new installation. A CSV export from TeslaFi, or of TeslaMate's positions table, can be brought in as well."));
}

// The settings, and the same sections one at a time for a new installation.
export async function openSettings(wizard) {
  const dlg = $("settings"), body = $("settings-body");
  const [setup, switches] = await Promise.all([getJSON("api/setup").catch(() => ({})), getJSON("api/settings").catch(() => ({}))]);
  dirty = false;
  const section = (title, nodes) => el(`<section></section>`, heading(title), ...nodes);
  const sections = [
    section("Connections", connections(setup, state.can || {})),
    wizard && !setup.home && section("Home", [homeSearch(setup)]),
    section("Units and prices", units(state.prefs || {})),
    section("Theme", theme()),
    section("Notify me when", notifications(setup, switches)),
    !SHARED && section(wizard ? "History from elsewhere" : "Your data", [backup(wizard)]),
  ].filter(Boolean);

  let at = 0;
  const last = sections.length - 1;
  const show = () => {
    sections.forEach((s, i) => { s.hidden = wizard && i !== at; });
    $("settings-steps").hidden = !wizard;
    $("settings-step").textContent = (at + 1) + " of " + sections.length;
    $("settings-back").disabled = at === 0;
    $("settings-next").textContent = at === last ? "Done" : "Next";
    body.scrollTop = 0;
  };
  $("settings-title").textContent = wizard ? "Welcome" : "Settings";
  $("settings-note").hidden = !wizard;
  $("settings-back").onclick = () => { at = Math.max(0, at - 1); show(); };
  $("settings-next").onclick = () => { if (at === last) dlg.close(); else { at++; show(); } };
  $("settings-close").onclick = () => dlg.close();
  dlg.onclose = async () => {
    // Closing the walk-through any way counts as having seen it.
    if (wizard) await put("api/prefs", { setup: "done" }).catch(() => {});
    if (dirty) location.reload();
  };
  body.replaceChildren(...sections);
  show();
  dlg.showModal();
}
$("open-settings").addEventListener("click", () => openSettings(false));
