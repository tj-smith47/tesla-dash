import { $, call, getJSON, json, SHARED, state } from "./core.js";
import { LANGUAGES, t } from "./lang.js";
import { findAddresses, searchBox } from "./search.js";
import { T, THEMES, customTheme, paint, swatches, themeName } from "./theme.js";
import { chip, chipRow, el, empty, heading, iconButton, inputRow, more, pick, openSheet, result, row, rowButton, say, selectRow, stat, stats, statusLine, switchRow } from "./ui.js";
import { dayTime } from "./units.js";

const put = (url, v) => getJSON(url, json("PUT", v));
// A change that redraws the page is applied when the dialog closes.
let dirty = false;

function connections(setup, can) {
  const line = (label, value, good) => pick(label, el(`<span class="mono ${good ? "ok" : "dim"}"></span>`, value));
  const link = (label, on, yes = t("setup.connected"), no = t("setup.notSetUp")) => line(label, on ? yes : no, on);
  const allowed = [can.nav && t("setup.navigation"), can.commands && t("setup.commands"), can.charging && t("setup.charging")].filter(Boolean).join(", ");
  return [
    line(t("setup.readings"), setup.lastReading ? t("setup.last", { when: dayTime(setup.lastReading) }) : t("setup.nothing"), setup.lastReading),
    link(t("body.title"), can.sender, allowed || t("setup.noneAllowed"), t("setup.readOnly")),
    link(t("setup.addresses"), setup.geocoder),
    link(t("layers.businesses"), setup.businesses, t("setup.loaded"), t("setup.notLoaded")),
    link(t("setup.routes"), setup.router),
    link(t("setup.notifications"), setup.alerts),
    empty(t("setup.note")),
  ];
}

function homeSearch(setup) {
  const form = el(`<div class="name-form"><label class="sr" for="home-find"></label><input id="home-find" autocomplete="street-address" enterkeyhint="search"></div>`);
  const [label, input] = form.children;
  label.textContent = input.placeholder = t("home.address");
  const hits = el(`<div class="list" role="listbox"></div>`), status = statusLine();
  hits.setAttribute("aria-label", t("home.address"));
  const save = async (h) => {
    try {
      await getJSON("api/places", json("POST", { name: t("place.home"), lat: h.lat, lon: h.lon, alert: false, home: true }));
      hits.replaceChildren();
      status.textContent = t("home.saved", { address: h.name });
      dirty = true;
    } catch (err) { status.textContent = t("common.saveFailed"); }
  };
  searchBox(input, hits, async (q) => {
    if (q.length < 2) return () => { hits.replaceChildren(); status.textContent = ""; };
    status.textContent = t("home.searching");
    const found = await findAddresses(q).catch(() => []);
    return () => {
      status.textContent = found.length ? "" : setup.geocoder ? t("home.notFound") : t("home.noSearch");
      hits.replaceChildren(...found.slice(0, 5).map((h) => result(h.name, h.detail || "", () => save(h))));
    };
  });
  return el(`<div></div>`, empty(t("home.note")), form, hits, status);
}

function units(prefs) {
  const save = (key) => (v) => put("api/prefs", { [key]: v }).then(() => { dirty = true; });
  const choice = (label, key, options) => selectRow(label, options, prefs[key] || options[0][0], (v) => save(key)(v).catch(() => {}), "set-" + key);
  const amount = (label, key, placeholder, attrs) => inputRow(label, { ...attrs, id: "set-" + key, placeholder, value: prefs[key] || "" }, save(key));
  const price = { type: "number", min: 0, step: 0.01 };
  return [
    choice(t("units.language"), "lang", [["", t("units.browserLanguage")], ...Object.entries(LANGUAGES)]),
    choice(t("drive.distance"), "distance", [["mi", t("units.miles")], ["km", t("units.kilometers")]]),
    choice(t("units.temperature"), "temperature", [["F", "Fahrenheit"], ["C", "Celsius"]]),
    choice(t("units.pressure"), "pressure", [["psi", "psi"], ["bar", "bar"], ["kPa", "kPa"]]),
    amount(t("units.currency"), "currency", "$", { maxLength: 4, size: 5 }),
    amount(t("units.price"), "price", "0.12", price),
    amount(t("units.priceFast"), "priceFast", t("units.samePrice"), price),
    empty(t("units.note")),
  ];
}

const COLORS = { bg: t("color.bg"), panel: t("color.panel"), row: t("color.row"), line: t("color.line"), text: t("color.text"), dim: t("color.dim"), accent: t("color.accent"), live: t("color.live"), ink: t("color.ink"), warn: t("color.warn") };
function theme() {
  let picked = localStorage.getItem("theme") || themeName;
  const status = statusLine(), choices = el(`<div class="themes" role="radiogroup"></div>`), inputs = {};
  choices.setAttribute("aria-label", t("theme.title"));
  const chosen = () => customTheme(Object.fromEntries(Object.keys(COLORS).map((k) => [k, inputs[k].value])));
  const colors = el(`<div class="colors"></div>`, ...Object.entries(COLORS).map(([k, label]) => {
    const input = inputs[k] = el(`<input type="color" data-key="${k}">`);
    input.value = T[k];
    input.addEventListener("input", () => paint(chosen()));
    return el(`<label></label>`, input, el(`<span></span>`, label));
  }));
  const draw = () => choices.replaceChildren(...swatches(picked, (key, theme) => {
    localStorage.setItem("theme", picked = key);
    paint(theme);
    for (const k of Object.keys(COLORS)) inputs[k].value = theme[k];
    dirty = true;
    draw();
  }));
  draw();
  const keep = chip(t("theme.save"), async () => {
    const { name, light, ...own } = chosen(), text = JSON.stringify(own);
    try { await put("api/prefs", { themeCustom: text }); } catch (err) { status.textContent = t("common.saveFailed"); return; }
    THEMES.custom = { ...own, name, light };
    localStorage.setItem("theme.custom", text);
    localStorage.setItem("theme", picked = "custom");
    dirty = true;
    draw();
    status.textContent = t("theme.saved");
  }, "primary");
  const everywhere = chip(t("theme.everywhere"), () => put("api/prefs", { theme: picked }).then(() => { status.textContent = t("theme.isDefault", { name: THEMES[picked].name }); }).catch(() => { status.textContent = t("common.saveFailed"); }));
  return [choices, more(t("theme.customize"), colors, chipRow([keep])), chipRow([everywhere]), status];
}

function notifications(setup, on) {
  const names = { alertSentry: t("notify.alarm"), alertUnlocked: t("notify.unlocked"), alertUnplugged: t("notify.unplugged"), alertUpdate: t("notify.update"), alertLowTire: t("notify.tire") };
  return [
    ...Object.entries(names).map(([key, label]) => switchRow(label, on[key], (want) => put("api/settings", { [key]: want }).then((s) => !!s[key]).catch(() => {}))),
    empty(setup.alerts ? t("notify.places") : t("notify.notConnected")),
  ];
}

const holding = (on) => [
  switchRow(t("hold.switch"), on.holdDestination, (want) => put("api/settings", { holdDestination: want }).then((s) => !!s.holdDestination).catch(() => {})),
  empty(t("hold.note")),
];

// The people who drive, the default first.
function driverList(names) {
  const box = el(`<div class="drivers"></div>`), status = statusLine();
  const save = (list) => put("api/driver-names", { drivers: list }).then((r) => {
    names = r.drivers;
    dirty = true;
    status.textContent = "";
    draw();
  }, () => say(status, t("common.invalid"), true));
  const draw = () => {
    const rows = names.map((name, i) => {
      const remove = iconButton("remove", t("driver.remove", { name }), () => save(names.filter((n) => n !== name)));
      const first = i ? chip(t("driver.makeDefault"), () => save([name, ...names.filter((n) => n !== name)])) : el(`<span class="mono dim"></span>`, t("driver.default"));
      return pick(name, el(`<span class="driver-actions"></span>`, first, remove));
    });
    const form = el(`<form class="name-form"><input maxlength="40" required autocomplete="off"><button></button></form>`);
    const [input, add] = form.children;
    input.placeholder = t("driver.name");
    input.setAttribute("aria-label", t("driver.name"));
    add.textContent = t("driver.add");
    form.addEventListener("submit", (e) => { e.preventDefault(); save([...names, input.value.trim()]); });
    box.replaceChildren(...rows, names.length < 8 ? form : "", status, empty(t("driver.note")));
  };
  draw();
  return box;
}

// Messages to a person when a drive begins: leaving one place, headed to
// another, or both.
function headsUps(setup) {
  const list = el(`<div></div>`), status = statusLine();
  const places = [["", t("headsup.anywhere")], ...(state.places || []).map((p) => [String(p.id), p.name])];
  const placeName = (id) => (places.find(([v]) => v === String(id)) || [])[1];
  const when = (h) => [h.from != null && t("headsup.leaving", { place: placeName(h.from) }), h.to != null && t("headsup.headedTo", { place: placeName(h.to) })].filter(Boolean).join(", ");
  const draw = async () => {
    const rules = await getJSON("api/headsup").catch(() => []);
    list.replaceChildren(...rules.map((h) => rowButton(() => form(h), h.name, when(h))));
  };
  const form = (h = { name: "", url: "", topic: "", from: null, to: null, message: t("headsup.default"), link: false }) => {
    const draft = { ...h }, id = (v) => v === "" ? null : Number(v);
    const field = (label, key, attrs) => inputRow(label, { value: draft[key], id: "hu-" + key, ...attrs }, async (v) => { draft[key] = v; });
    const say = (text) => { status.textContent = text; };
    const save = async () => {
      const res = await call("api/headsup", json("POST", draft));
      if (!res.ok) { say(await res.text()); return null; }
      return res.json();
    };
    const box = el(`<div class="charge-control"></div>`,
      field(t("headsup.for"), "name", { placeholder: "Sam" }),
      selectRow(t("headsup.from"), places, draft.from == null ? "" : String(draft.from), (v) => { draft.from = id(v); }, "hu-from"),
      selectRow(t("headsup.to"), places, draft.to == null ? "" : String(draft.to), (v) => { draft.to = id(v); }, "hu-to"),
      field(t("headsup.message"), "message", { maxLength: 500 }),
      field(t("headsup.url"), "url", { type: "url", placeholder: "https://ntfy.sh/" }),
      field(t("headsup.topic"), "topic", {}),
      setup.publicURL ? switchRow(t("headsup.link"), draft.link, async (want) => (draft.link = want)) : "",
      chipRow([
        chip(t("common.save"), async () => { if (await save()) { say(t("common.saved")); box.remove(); draw(); } }, "primary"),
        chip(t("headsup.test"), async () => {
          const saved = await save();
          if (!saved) return;
          draft.id = saved.id;
          const res = await call("api/headsup/" + saved.id + "/test", { method: "POST" });
          say(res.ok ? t("headsup.tested") : await res.text());
          draw();
        }),
        h.id && chip(t("common.delete"), async () => { await call("api/headsup/" + h.id, { method: "DELETE" }); box.remove(); draw(); }),
        chip(t("common.cancel"), () => box.remove()),
      ].filter(Boolean)));
    list.after(box);
  };
  draw();
  return [list, chipRow([chip(t("headsup.add"), () => form())]), status,
    empty(t("headsup.note"))];
}

function backup(wizard) {
  const status = statusLine(), pickFile = el(`<input type="file" class="sr" accept=".gz,.ndjson,.csv">`);
  pickFile.addEventListener("change", async () => {
    const file = pickFile.files[0];
    if (!file) return;
    status.textContent = t("backup.bringing", { file: file.name });
    try {
      const res = await call("api/backup", { method: "POST", body: file }), text = await res.text();
      status.textContent = res.ok ? text : t("backup.failed") + ": " + text;
      dirty = dirty || res.ok;
    } catch (err) { status.textContent = t("backup.failed"); }
    pickFile.value = "";
  });
  const bring = el(`<label class="chip export"></label>`, t("backup.bring"), pickFile);
  // A new installation has nothing to download yet, only history to bring.
  if (wizard) return el(`<div></div>`, empty(t("backup.welcome")), chipRow([bring]), status);
  return el(`<div></div>`,
    chipRow([el(`<a class="chip export" href="api/backup" download></a>`, t("backup.download")), bring]), status,
    empty(t("backup.note")));
}

// What Tesla will bill for this month so far. Tesla prices in US dollars
// whatever currency the site shows.
function usage(u) {
  const KINDS = { signals: t("usage.signals"), commands: t("usage.commands"), data: t("usage.data"), wakes: t("usage.wakes") };
  const usd = (v) => "$" + v.toFixed(2);
  // The first month is projected from the day counting began.
  const begun = new Date(u.lines[0].since), start = new Date(u.month + "-01T00:00:00Z"), end = new Date(start);
  end.setUTCMonth(end.getUTCMonth() + 1);
  const share = Math.max((Date.now() - begun) / (end - begun), 0.01);
  const cells = u.lines.map((l) => stat(KINDS[l.kind], usd(l.cost), l.count.toLocaleString()));
  cells.unshift(stat(t("usage.sofar"), t("usage.of", { cost: usd(u.total), free: usd(u.discount) }), t("usage.projected", { cost: usd(u.total / share) }), true));
  return [stats(...cells), empty(t(u.requests ? "usage.note" : "usage.signalsOnly"))];
}

// The settings, and the same sections one at a time for a new installation.
export async function openSettings(wizard) {
  const dlg = $("settings"), body = $("settings-body");
  const [setup, switches, used, drivers] = await Promise.all([getJSON("api/setup").catch(() => ({})), getJSON("api/settings").catch(() => ({})), wizard || SHARED ? null : getJSON("api/usage").catch(() => null),
    wizard || SHARED ? null : getJSON("api/driver-names").catch(() => null)]);
  dirty = false;
  const section = (title, nodes) => el(`<section></section>`, heading(title), ...nodes);
  const sections = [
    section(t("setup.title"), connections(setup, state.can || {})),
    wizard && !setup.home && section(t("place.home"), [homeSearch(setup)]),
    section(t("units.title"), units(state.prefs || {})),
    section(t("theme.title"), theme()),
    section(t("notify.title"), notifications(setup, switches)),
    !wizard && !SHARED && state.can?.nav && section(t("hold.title"), holding(switches)),
    drivers && section(t("drivers.title"), [driverList(drivers.drivers)]),
    !wizard && !SHARED && section(t("headsup.title"), headsUps(setup)),
    used?.lines?.length && section(t("usage.title"), usage(used)),
    !SHARED && section(wizard ? t("backup.elsewhere") : t("backup.title"), [backup(wizard)]),
  ].filter(Boolean);

  let at = 0;
  const last = sections.length - 1;
  const show = () => {
    sections.forEach((s, i) => { s.hidden = wizard && i !== at; });
    $("settings-steps").hidden = !wizard;
    $("settings-step").textContent = t("settings.position", { at: at + 1, of: sections.length });
    $("settings-back").disabled = at === 0;
    $("settings-next").textContent = at === last ? t("common.done") : t("common.next");
    body.scrollTop = 0;
  };
  $("settings-title").textContent = wizard ? t("settings.welcome") : t("settings.title");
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

// The Tesla account the site is signed in with, behind its picture in the
// corner. A login that may not read the profile leaves the button out.
if (!SHARED) getJSON("api/profile").then((p) => {
  const face = () => (p.picture ? Object.assign(el(`<img alt="">`), { src: "api/profile/picture" }) : el(`<span aria-hidden="true"></span>`, (p.name || "?")[0].toUpperCase()));
  const open = $("open-profile");
  open.replaceChildren(face());
  open.hidden = false;
  open.addEventListener("click", () => openSheet(t("profile.title"),
    el(`<div class="profile"></div>`, face(), el(`<span></span>`, el(`<b></b>`, p.name), el(`<span class="dim"></span>`, p.email))),
    heading(t("profile.cars")), ...(state.now?.cars || []).map((c) => row(c.name || c.model, c.name ? c.model : ""))));
}).catch(() => {});
