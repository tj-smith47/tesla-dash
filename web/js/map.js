import { $, BASE, SHARED, page, phone, reducedMotion, state } from "./core.js";
import { near, title } from "./drives.js";
import { lang, t } from "./lang.js";
import { T, flavor } from "./theme.js";
import { el } from "./ui.js";

export const map = new maplibregl.Map({
  container: "map",
  attributionControl: { compact: true },
  locale: { "Map.Title": t("map.label"), "Marker.Title": t("map.marker"), "AttributionControl.ToggleAttribution": t("map.attribution") },
  dragRotate: false,
  pitchWithRotate: false,
  center: [-98, 39],
  zoom: 3,
  maxZoom: 18,
  style: {
    version: 8,
    glyphs: BASE + "fonts/{fontstack}/{range}.pbf",
    sprite: BASE + "sprites/dark",
    sources: {
      protomaps: {
        type: "vector",
        tiles: [BASE + "tiles/{z}/{x}/{y}"],
        maxzoom: 15,
        attribution: '<a href="https://protomaps.com">Protomaps</a> © <a href="https://openstreetmap.org">OpenStreetMap</a>',
      },
    },
    // Shops and other points of interest are left out: the page is about the
    // car's own stops, and their icons would compete with the stop markers.
    layers: basemaps.layers("protomaps", flavor(), { lang }).filter((l) => !l.id.startsWith("pois")),
  },
});
map.touchZoomRotate.disableRotation();

const collection = (features) => ({ type: "FeatureCollection", features });
const line = (coordinates, properties = {}) => ({ type: "Feature", properties, geometry: { type: "LineString", coordinates } });
// The style has to be loaded before anything can be drawn on it.
export const ready = new Promise((resolve) => map.on("load", () => {
  for (const id of ["route", "done", "ahead", "plan"]) map.addSource(id, { type: "geojson", data: collection([]) });
  const round = { "line-cap": "round", "line-join": "round" };
  const kind = (k) => ["==", ["get", "kind"], k];
  map.addLayer({ id: "route-glow", type: "line", source: "route", filter: ["!=", ["get", "kind"], "estimated"], layout: round, paint: { "line-color": ["case", kind("self"), T.live, T.accent], "line-opacity": 0.24, "line-width": 16, "line-blur": 8 } });
  // A dashed line says "roughly this way": the car did not report these points.
  map.addLayer({ id: "route-estimated", type: "line", source: "route", filter: kind("estimated"), layout: { "line-join": "round" }, paint: { "line-color": T.accent, "line-opacity": 0.75, "line-width": 3, "line-dasharray": [1.5, 2] } });
  map.addLayer({ id: "route", type: "line", source: "route", filter: ["!=", ["get", "kind"], "estimated"], layout: round, paint: { "line-color": ["case", kind("self"), T.live, T.accent], "line-width": 4 } });
  // The road the car plans to take from where it is now.
  map.addLayer({ id: "ahead", type: "line", source: "ahead", layout: { "line-join": "round" }, paint: { "line-color": T.text, "line-opacity": 0.55, "line-width": 2.5, "line-dasharray": [0.5, 2] } });
  map.addLayer({ id: "plan", type: "line", source: "plan", layout: round, paint: { "line-color": T.accent, "line-opacity": 0.9, "line-width": 4 } });
  map.addLayer({ id: "done", type: "line", source: "done", layout: round, paint: { "line-color": T.text, "line-width": 4 } });
  resolve();
}));
// Draws one of the lines above, or clears it when there is nothing to draw.
export function drawLine(id, coordinates) { map.getSource(id)?.setData(coordinates ? line(coordinates) : collection([])); }

export const car = new maplibregl.Marker({
  rotationAlignment: "map",
  element: el(`<svg class="car" viewBox="-12 -20 24 40" aria-hidden="true"></svg>`),
});
export const ring = new maplibregl.Marker({
  element: el(`<svg class="ring" viewBox="0 0 80 80" fill="none" stroke="${T.accent}" aria-hidden="true"><circle cx="40" cy="40" r="20" stroke-width="1.5"/><circle class="spin" cx="40" cy="40" r="30" stroke-width="1" stroke-opacity="0.55" stroke-dasharray="2 6"/><path d="M40 2 V10 M40 70 V78 M2 40 H10 M70 40 H78" stroke-width="1.5"/></svg>`),
});
export const drop = new maplibregl.Marker({
  anchor: "bottom",
  element: el(`<svg class="drop" viewBox="0 0 22 30" aria-hidden="true"><path d="M11 29 C11 29 21 17 21 11 A10 10 0 0 0 1 11 C1 17 11 29 11 29 Z" fill="${T.text}" stroke="${T.bg}"/><circle cx="11" cy="11" r="4" style="fill: var(--car, #2a6ff0)"/></svg>`),
});
// Where the car is headed, shown while it drives with navigation on.
export const flag = new maplibregl.Marker({
  anchor: "bottom-left",
  element: el(`<svg class="flag" viewBox="0 0 22 28" aria-hidden="true"><path d="M2 27 V2" stroke="${T.text}" stroke-width="2.5" stroke-linecap="round"/><path d="M3 3 H19 L15 8.5 L19 14 H3 Z" fill="${T.live}" stroke="${T.bg}"/></svg>`),
});

// The part of the map in view, as the server's searches take it.
export function viewBox() {
  const b = map.getBounds();
  return [b.getWest(), b.getSouth(), b.getEast(), b.getNorth()].map((v) => v.toFixed(4)).join(",");
}
// Puts a spot in the middle of what the panels leave free of the map. The map
// would keep a padding for every later move and add it to that move's own.
export function flyTo(spot, zoom) {
  const { top, bottom, left, right } = padding();
  map.flyTo({ center: [spot.lon, spot.lat], zoom: Math.max(map.getZoom(), zoom), duration: reducedMotion ? 0 : 900, offset: [(left - right) / 2, (top - bottom) / 2] });
}

export function padding() {
  const side = $("side").getBoundingClientRect(), header = document.querySelector("header").getBoundingClientRect();
  // Whatever lies along the bottom of the map: the player, the vehicle bar
  // and, on a phone, the feed sheet. The topmost of them bounds the view.
  const low = [$("player"), $("vitals")].filter((n) => !n.hidden && n.getClientRects().length).map((n) => n.getBoundingClientRect().top);
  if (phone.matches) low.push(side.top);
  // The first framing can come before the vehicle bar has its figures and
  // shows; its place is kept all the same.
  else if (!SHARED && $("vitals").hidden) low.push(innerHeight - 64);
  const bottom = innerHeight - Math.min(innerHeight, ...low);
  // A tall sheet can leave no map at all, and a view framed into nothing
  // has no center; some room is always kept.
  if (phone.matches) return { top: header.bottom + 30, bottom: Math.max(0, Math.min(bottom + 30, innerHeight - header.bottom - 150)), left: 40, right: 40 };
  return { top: header.bottom + 50, bottom: bottom + 50, left: side.right + 50, right: 60 };
}

export function fit(drives) {
  if (!drives.length) return;
  const box = new maplibregl.LngLatBounds();
  for (const d of drives) for (const p of d.track) box.extend([p[2], p[1]]);
  map.fitBounds(box, { padding: padding(), maxZoom: 15, duration: reducedMotion ? 0 : 900 });
}

export function placeCar() {
  const now = state.now;
  if (!now || !now.at) return;
  // A moving car points the way it last travelled.
  const track = now.driving && state.drives.length ? state.drives[state.drives.length - 1].track : [];
  const [a, b] = track.slice(-2);
  car.setLngLat([now.lon, now.lat]).setRotation(b ? bearing({ lat: a[1], lon: a[2] }, { lat: b[1], lon: b[2] }, b[1]) : 0).addTo(map);
  if (now.dest) flag.setLngLat([now.dest.lon, now.dest.lat]).addTo(map); else flag.remove();
  drawAhead();
}
// The car's own route, left out where the plan already draws the way to the
// same stop: the two differ a little and would show as a doubled line.
let planned = [];
function drawAhead() {
  const now = state.now, drawn = now?.dest && planned.some((s) => near(s, now.dest));
  drawLine("ahead", !drawn && now?.route && now.route.map(([lat, lon]) => [lon, lat]));
}
// Degrees from north. A degree of longitude is shorter by the cosine of the
// latitude.
export function bearing(a, b, lat) { return Math.atan2((b.lon - a.lon) * Math.cos(lat * Math.PI / 180), b.lat - a.lat) * 180 / Math.PI; }
// Frames the car, together with its destination while it is driving to one.
export function showNow(ms) {
  const now = state.now;
  if (now.dest) map.fitBounds(new maplibregl.LngLatBounds().extend([now.lon, now.lat]).extend([now.dest.lon, now.dest.lat]), { padding: padding(), maxZoom: 15, duration: ms });
  else map.easeTo({ center: [now.lon, now.lat], zoom: ms ? 15 : 12, duration: ms });
}

// A drive's track split into runs of one kind, so each can be drawn its
// own way. Flags describe the stretch that ends at a point.
function features(drives) {
  const out = [];
  for (const d of drives) {
    let run = null;
    for (let i = 1; i < d.track.length; i++) {
      const p = d.track[i], q = d.track[i - 1];
      const kind = p[3] & 1 ? "estimated" : p[3] & 2 ? "self" : "manual";
      if (!run || run.properties.kind !== kind) out.push(run = line([[q[2], q[1]]], { kind }));
      run.geometry.coordinates.push([p[2], p[1]]);
    }
  }
  return out;
}

let pins = [];
export function drawRoutes(drives) {
  map.getSource("route").setData(collection(features(drives)));
  drawLine("done", null);
  pins.forEach((p) => p.remove());
  const seen = [];
  pins = [];
  for (const d of drives) for (const e of [d.from, d.to]) {
    // One marker per spot, however many drives start or end there.
    if (seen.some((o) => near(o, e))) continue;
    seen.push(e);
    pins.push(pinButton("pin", title(e), e, () => page.openPlace(e)));
  }
}
// The planned trip: the road to each stop still ahead and a numbered pin on
// each stop, n. Called with nothing, it clears them.
let planPins = [];
export function drawTrip(stops = [], lines = []) {
  map.getSource("plan")?.setData(collection(lines.map((l) => line(l.map(([lat, lon]) => [lon, lat])))));
  planned = lines.length ? stops : [];
  if ($("player").hidden) drawAhead();
  for (const pin of planPins) pin.remove();
  planPins = stops.map((s) => new maplibregl.Marker({ element: el(`<span class="plan-pin">${s.n}</span>`) }).setLngLat([s.lon, s.lat]).addTo(map));
  if (!stops.length) return;
  const box = new maplibregl.LngLatBounds();
  for (const s of stops) box.extend([s.lon, s.lat]);
  for (const l of lines) for (const [lat, lon] of l) box.extend([lon, lat]);
  map.fitBounds(box, { padding: padding(), maxZoom: 15, duration: reducedMotion ? 0 : 900 });
}
// A button on the map. The click stops there, so the map does not take it too.
export function pinButton(kind, label, spot, onClick, icon = "") {
  const pin = el(`<button class="${kind}">${icon}</button>`);
  pin.setAttribute("aria-label", label);
  pin.addEventListener("click", (ev) => { ev.stopPropagation(); onClick(); });
  return new maplibregl.Marker({ element: pin }).setLngLat([spot.lon, spot.lat]).addTo(map);
}

// A pinch or a ctrl-scroll means the map, wherever on the page it lands. The
// browser would otherwise enlarge the whole page, panels and all. On the map
// itself MapLibre already handles ctrl-scroll and touch pinches.
document.addEventListener("wheel", (e) => {
  if (!e.ctrlKey) return;
  e.preventDefault();
  if (!e.target.closest("#map")) map.zoomTo(map.getZoom() - e.deltaY / 100, { duration: 0 });
}, { passive: false });
// Safari reports a trackpad pinch as gesture events, with no touches. A page
// that is enlarged all the same keeps its own pinch, the only way back.
const enlarged = () => window.visualViewport?.scale > 1.01;
let pinchFrom = null, fingers = 0;
for (const t of ["touchstart", "touchend", "touchcancel"]) document.addEventListener(t, (e) => { fingers = e.touches.length; }, { passive: true });
document.addEventListener("gesturestart", (e) => {
  if (enlarged()) return;
  e.preventDefault();
  pinchFrom = map.getZoom();
});
document.addEventListener("gesturechange", (e) => {
  if (pinchFrom == null) return;
  e.preventDefault();
  if (!fingers || !e.target.closest("#map")) map.zoomTo(pinchFrom + Math.log2(e.scale), { duration: 0 });
});
document.addEventListener("gestureend", () => { pinchFrom = null; });
