import { $, getJSON, state } from "./core.js";
import { apart } from "./drives.js";
import { t } from "./lang.js";
import { drop, map, pinButton, ready, viewBox } from "./map.js";
import { openPlace } from "./place.js";
import { T, mix, swatches, themeName } from "./theme.js";
import { el, result } from "./ui.js";

// What an overlay shows in the part of the map in view, or nothing when it is
// off or the map is zoomed too far out. A slower, older answer comes back as
// null, so it cannot replace a newer one.
const latest = {};
async function inView(key, minZoom) {
  const mine = latest[key] = (latest[key] || 0) + 1;
  let found = [];
  if (state[key] && map.getZoom() >= minZoom) found = await getJSON(`api/${key}?bbox=` + viewBox()).catch(() => []);
  return mine === latest[key] ? found : null;
}

// Tesla chargers in view, from the map data kept at home: where they are,
// not whether a stall is free. Zoomed far out there are more than is useful
// to draw.
const BOLT = '<svg aria-hidden="true" width="12" height="12" viewBox="0 0 12 12" fill="currentColor"><path d="M7 0 L2 7 H5.5 L4.5 12 L10 5 H6.5 Z"/></svg>';
let chargerPins = [];
async function loadChargers() {
  const found = await inView("chargers", 6.5);
  if (!found) return;
  chargerPins.forEach((m) => m.remove());
  chargerPins = found.map((c) => pinButton("charger", c.name + ", " + c.detail, c, () => openPlace({ name: "", address: [c.name, c.detail].filter(Boolean).join(", "), lat: c.lat, lon: c.lon, saved: false }), BOLT));
}

// Businesses in view, drawn by the map itself so labels that would overlap
// are left out, the way any map thins its place names. Shown only zoomed in
// to a neighborhood.
async function loadBusinesses() {
  const found = await inView("businesses", 14);
  if (found) map.getSource("businesses").setData({ type: "FeatureCollection", features: found.map((h) => ({ type: "Feature", geometry: { type: "Point", coordinates: [h.lon, h.lat] }, properties: h })) });
}
const load = { chargers: loadChargers, businesses: loadBusinesses };

ready.then(() => {
  map.addSource("businesses", { type: "geojson", data: { type: "FeatureCollection", features: [] } });
  map.addLayer({
    id: "businesses", type: "symbol", source: "businesses",
    layout: { "text-field": ["get", "name"], "text-font": ["Noto Sans Regular"], "text-size": 11, "text-anchor": "top", "text-offset": [0, 0.5], "text-max-width": 8, "text-optional": false, "icon-optional": true },
    paint: { "text-color": mix(T.dim, T.text, 0.4), "text-halo-color": T.bg, "text-halo-width": 1.2 },
  });
  map.addLayer({ id: "business-dots", type: "circle", source: "businesses", paint: { "circle-radius": 3, "circle-color": mix(T.accent, T.text, 0.3), "circle-stroke-color": T.bg, "circle-stroke-width": 1 } }, "businesses");
  const open = (h) => {
    drop.setLngLat([h.lon, h.lat]).addTo(map);
    openPlace({ name: "", address: [h.name, h.detail].filter(Boolean).join(", "), lat: h.lat, lon: h.lon, saved: false, category: h.category, phone: h.phone, website: h.website });
  };
  // Dots crowd together where their names cannot all be drawn, so a click
  // takes every business under the finger: one opens, several are listed.
  let listed = null;
  map.on("click", (e) => {
    listed?.remove();
    const r = 16, seen = new Set(), here = { lat: e.lngLat.lat, lon: e.lngLat.lng };
    const under = map.queryRenderedFeatures([[e.point.x - r, e.point.y - r], [e.point.x + r, e.point.y + r]], { layers: ["businesses", "business-dots"] })
      .map((f) => f.properties)
      .filter((h) => !seen.has(h.name + h.lat + h.lon) && seen.add(h.name + h.lat + h.lon))
      .sort((p, q) => apart(here, p) - apart(here, q));
    if (under.length === 1) return open(under[0]);
    if (!under.length) return;
    const list = el(`<div role="listbox"></div>`, ...under.map((h) => result(h.name, h.category || h.detail || "", () => { listed?.remove(); open(h); })));
    list.setAttribute("aria-label", t("layers.businessesHere"));
    listed = new maplibregl.Popup({ closeButton: false, maxWidth: "280px", className: "biz-pop" }).setLngLat(e.lngLat).setDOMContent(list).addTo(map);
  });
  for (const id of ["businesses", "business-dots"]) {
    map.on("mouseenter", id, () => { map.getCanvas().style.cursor = "pointer"; });
    map.on("mouseleave", id, () => { map.getCanvas().style.cursor = ""; });
  }
  for (const [key, draw] of Object.entries(load)) {
    map.on("moveend", () => { if (state[key]) draw(); });
    draw();
  }
});

// The map is drawn from the theme at load, so a change starts the page again.
$("themes").append(...swatches(themeName, (key) => { localStorage.setItem("theme", key); location.reload(); }));

$("layers").addEventListener("click", () => {
  const open = $("layer-menu").hidden;
  $("layer-menu").hidden = !open;
  $("layers").setAttribute("aria-expanded", open);
});
document.querySelectorAll("[data-layer]").forEach((b) => {
  const key = b.dataset.layer;
  b.setAttribute("aria-pressed", !!state[key]);
  b.addEventListener("click", () => {
    state[key] = !state[key];
    localStorage.setItem("layer." + key, state[key] ? "on" : "off");
    b.setAttribute("aria-pressed", state[key]);
    if (load[key]) load[key]();
    else $("vitals").hidden = !state.vehicle || !$("vitals").children.length;
  });
});
