import { t } from "./lang.js";
import { el } from "./ui.js";

// A theme is ten colors. The page, the map and the lines drawn on it all
// take theirs from these.
//   bg     behind everything, and the map's land
//   panel  boxes over the map          row   raised rows inside a box
//   line   borders                     text, dim   words and quieter words
//   accent buttons, routes, focus      live  the car's own and live things
//   ink    words on an accent button   warn  cautions
//
// The presets are Tesla's paints since 2021, so adding one is adding a line
// here: its name and the paint, as near as a screen shows it. live is given
// where the usual teal would sit too close to the accent.
const PAINTS = {
  "deep-blue": ["Deep Blue Metallic", "#1f55b0"],
  "marine-blue": ["Marine Blue", "#2f6f9f"],
  "glacier-blue": ["Glacier Blue", "#9db9cf"],
  "ultra-red": ["Ultra Red", "#d51f30", "#ffd166"],
  "red-multi-coat": ["Red Multi-Coat", "#a81d2c", "#ffd166"],
  "midnight-cherry-red": ["Midnight Cherry Red", "#6b1a2d", "#ffd166"],
  "solid-black": ["Solid Black", "#08090a"],
  "diamond-black": ["Diamond Black", "#1a1c22"],
  "midnight-silver": ["Midnight Silver Metallic", "#434a54"],
  "stealth-grey": ["Stealth Grey", "#5b5e62"],
  quicksilver: ["Quicksilver", "#a9afb6"],
  "lunar-silver": ["Lunar Silver", "#bcbfc2"],
  "stainless-steel": ["Stainless Steel", "#8c8f91"],
};
const luminance = (hex) => [0, 1, 2].reduce((s, i) => s + parseInt(hex.slice(1 + i * 2, 3 + i * 2), 16) * [0.2126, 0.7152, 0.0722][i], 0) / 255;
// A color part of the way from one to another.
export function mix(from, to, part) {
  const ch = (hex, i) => parseInt(hex.slice(1 + i * 2, 3 + i * 2), 16);
  return "#" + [0, 1, 2].map((i) => Math.round(ch(from, i) + (ch(to, i) - ch(from, i)) * part).toString(16).padStart(2, "0")).join("");
}
// A dark page tinted with the paint. The accent is the paint, lightened
// until it reads on that page: a grey paint needs more of it than a red one.
function fromPaint([name, paint, live = "#5ff2e0"]) {
  const ch = [1, 3, 5].map((i) => parseInt(paint.slice(i, i + 2), 16)), vivid = (Math.max(...ch) - Math.min(...ch)) / (Math.max(...ch) || 1) > 0.35;
  let accent = paint;
  while (luminance(accent) < (vivid ? 0.36 : 0.7)) accent = mix(accent, "#ffffff", 0.08);
  // A strong color tints the page with half as much of itself as a grey.
  const k = vivid ? 0.55 : 1;
  return { name, bg: mix("#07090c", paint, 0.07 * k), panel: mix("#0c0f13", paint, 0.09 * k), row: mix("#141820", paint, 0.16 * k), line: mix("#20262f", paint, 0.26 * k), text: mix("#eef1f5", paint, 0.04), dim: mix("#9aa3b0", paint, 0.1), accent, live, ink: "#06090d", warn: "#ffb454" };
}
export const THEMES = {
  ...Object.fromEntries(Object.entries(PAINTS).map(([key, paint]) => [key, fromPaint(paint)])),
  // The one light theme: a white car is a bright page.
  "pearl-white": { name: "Pearl White Multi-Coat", light: true, bg: "#eef2f6", panel: "#ffffff", row: "#f1f5f9", line: "#cfd8e3", text: "#0f1b2a", dim: "#536579", accent: "#1f6feb", live: "#0a9e8a", ink: "#ffffff", warn: "#a15c00" },
};
export function customTheme(colors) { return { ...colors, name: t("theme.custom"), light: luminance(colors.bg) > 0.5 }; }
// The owner's own colors, kept on the device so the first paint has them.
try {
  const c = JSON.parse(localStorage.getItem("theme.custom") || "null");
  if (c && /^#[0-9a-f]{6}$/.test(c.bg || "")) THEMES.custom = customTheme({ ...THEMES["deep-blue"], ...c });
} catch (err) { /* A damaged entry leaves the presets. */ }
// The device's own choice, else the site's default (THEME), else the paint
// nearest the car's own, else Deep Blue Metallic. THEME_ACCENT recolors the
// accent of whichever preset is in use.
const WAS = { midnight: "deep-blue", graphite: "stealth-grey", ember: "ultra-red", forest: "deep-blue", daylight: "pearl-white" };
function nearest(color) {
  if (!/^#[0-9a-f]{6}$/i.test(color || "")) return "";
  const far = (hex) => [1, 3, 5].reduce((s, i) => s + (parseInt(hex.slice(i, i + 2), 16) - parseInt(color.slice(i, i + 2), 16)) ** 2, 0);
  return luminance(color) > 0.85 ? "pearl-white" : Object.keys(PAINTS).reduce((best, key) => (far(PAINTS[key][1]) < far(PAINTS[best][1]) ? key : best));
}
export const themeName = [localStorage.getItem("theme"), localStorage.getItem("theme.default")].map((n) => WAS[n] || n).find((n) => THEMES[n]) || nearest(localStorage.getItem("car.color")) || "deep-blue";
export const T = { ...THEMES[themeName] };
if (/^#[0-9a-f]{6}$/i.test(localStorage.getItem("theme.accent") || "")) T.accent = localStorage.getItem("theme.accent");
// paint puts a theme's colors on the page. The map keeps the colors it was
// drawn with until the page loads again.
export function paint(T) {
  const root = document.documentElement.style;
  for (const [name, value] of Object.entries({ bg: T.bg, panel: T.panel, row: T.row, line: T.line, "line-soft": mix(T.line, T.bg, 0.2), text: T.text, dim: T.dim, blue: T.accent, self: T.live, ink: T.ink, warn: T.warn, bad: T.light ? "#b3261e" : "#ff8f8f", ok: T.light ? "#1a7f43" : "#7dff9a" })) root.setProperty("--" + name, value);
  root.colorScheme = T.light ? "light" : "dark";
}
paint(T);

// The map's colors, worked out from the theme: land is the background, and
// water, parks, roads and names are steps from it toward the other colors.
export function flavor() {
  const f = { ...basemaps.namedFlavor(T.light ? "light" : "dark") };
  const land = T.bg, green = mix(land, "#1f9a55", T.light ? 0.16 : 0.1), built = mix(land, T.text, 0.035);
  const road = { other: mix(land, T.line, 0.6), minor: mix(land, T.line, 0.6), link: T.line, major: T.line, highway: mix(T.line, T.dim, 0.3) };
  if (T.light) Object.assign(road, { other: T.panel, minor: T.panel, link: T.panel, major: T.panel, highway: mix(T.panel, T.warn, 0.25) });
  for (const key of Object.keys(f)) {
    if (typeof f[key] !== "string") continue;
    if (key.includes("halo")) f[key] = land;
    else if (key.includes("casing")) f[key] = T.light ? T.line : land;
    else if (key.includes("label")) f[key] = mix(T.dim, land, 0.3);
    else {
      const kind = Object.keys(road).find((k) => key.replace(/^(tunnel|bridges)_/, "").startsWith(k));
      if (kind) f[key] = road[kind];
    }
  }
  Object.assign(f, {
    background: land, earth: land, water: mix(land, T.accent, T.light ? 0.3 : 0.1), buildings: built, pier: built,
    park_a: green, park_b: green, wood_a: green, wood_b: green, scrub_a: green, scrub_b: green,
    zoo: green, glacier: mix(land, T.text, 0.06), sand: built, beach: built,
    hospital: built, industrial: mix(land, T.text, 0.02), school: built, pedestrian: mix(land, T.text, 0.02),
    aerodrome: built, runway: mix(land, T.line, 0.7), military: mix(land, T.text, 0.02),
    railway: mix(land, T.line, 0.7), boundaries: mix(T.line, T.dim, 0.15),
    city_label: T.dim, state_label: mix(T.dim, land, 0.5), country_label: mix(T.dim, land, 0.3), ocean_label: mix(land, T.accent, 0.5),
  });
  if (f.landcover) for (const k of Object.keys(f.landcover)) f.landcover[k] = k === "glacier" ? mix(land, T.text, 0.06) : k === "forest" ? mix(land, "#1f9a55", T.light ? 0.12 : 0.06) : land;
  return f;
}

// One button per theme, each showing its background and accent.
export function swatches(checked, onPick) {
  return Object.entries(THEMES).map(([key, theme]) => {
    const b = el(`<button class="swatch" role="radio"></button>`);
    b.title = theme.name;
    b.setAttribute("aria-label", t("theme.named", { name: theme.name }));
    b.setAttribute("aria-checked", key === checked);
    b.style.background = `linear-gradient(135deg, ${theme.bg} 50%, ${theme.accent} 50%)`;
    b.addEventListener("click", () => onPick(key, theme));
    // The row scrolls; the one in use should not start out of sight.
    if (key === checked) requestAnimationFrame(() => b.scrollIntoView({ block: "nearest", inline: "center" }));
    return b;
  });
}

// The site's own default theme and accent, set where it is installed, apply
// to a device that has not picked a theme itself.
export function siteTheme(name, accent) {
  const was = [localStorage.getItem("theme.default") || "", localStorage.getItem("theme.accent") || ""];
  if (was[0] === (name || "") && was[1] === (accent || "")) return;
  localStorage.setItem("theme.default", name || "");
  localStorage.setItem("theme.accent", accent || "");
  const want = WAS[name] || name;
  if (was[1] !== (accent || "") || (!localStorage.getItem("theme") && THEMES[want] && want !== themeName)) location.reload();
}
