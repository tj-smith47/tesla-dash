import { t } from "./lang.js";
import { el } from "./ui.js";

// A theme is ten colors. The page, the map and the lines drawn on it all
// take theirs from these, so adding a preset is adding one entry here.
//   bg     behind everything, and the map's land
//   panel  boxes over the map          row   raised rows inside a box
//   line   borders                     text, dim   words and quieter words
//   accent buttons, routes, focus      live  the car's own and live things
//   ink    words on an accent button   warn  cautions
export const THEMES = {
  midnight: { name: t("theme.midnight"), bg: "#070d18", panel: "#0b1422", row: "#12233a", line: "#1d3350", text: "#e6f0fb", dim: "#8fa6c2", accent: "#4da3ff", live: "#5ff2e0", ink: "#041020", warn: "#ffb454" },
  graphite: { name: t("theme.graphite"), bg: "#0e0f11", panel: "#16181b", row: "#202327", line: "#30343a", text: "#eceef1", dim: "#9aa1ab", accent: "#d7dce3", live: "#7fe0c3", ink: "#0e0f11", warn: "#ffb454" },
  ember: { name: t("theme.ember"), bg: "#120b09", panel: "#1b110e", row: "#2a1a15", line: "#43291f", text: "#f7ebe4", dim: "#bd9d8d", accent: "#ff7a45", live: "#ffd166", ink: "#1a0a04", warn: "#ffd166" },
  forest: { name: t("theme.forest"), bg: "#08120d", panel: "#0d1a13", row: "#15291e", line: "#22412f", text: "#e6f5ec", dim: "#8fb39f", accent: "#4fd18b", live: "#b6f09c", ink: "#04140b", warn: "#ffb454" },
  daylight: { name: t("theme.daylight"), light: true, bg: "#eef2f6", panel: "#ffffff", row: "#f1f5f9", line: "#cfd8e3", text: "#0f1b2a", dim: "#536579", accent: "#1f6feb", live: "#0a9e8a", ink: "#ffffff", warn: "#a15c00" },
};
const luminance = (hex) => [0, 1, 2].reduce((s, i) => s + parseInt(hex.slice(1 + i * 2, 3 + i * 2), 16) * [0.2126, 0.7152, 0.0722][i], 0) / 255;
export function customTheme(colors) { return { ...colors, name: t("theme.custom"), light: luminance(colors.bg) > 0.5 }; }
// The owner's own colors, kept on the device so the first paint has them.
try {
  const c = JSON.parse(localStorage.getItem("theme.custom") || "null");
  if (c && /^#[0-9a-f]{6}$/.test(c.bg || "")) THEMES.custom = customTheme({ ...THEMES.midnight, ...c });
} catch (err) { /* A damaged entry leaves the presets. */ }
// The device's own choice, else the site's default (THEME), else Midnight.
// THEME_ACCENT recolors the accent of whichever preset is in use.
export const themeName = [localStorage.getItem("theme"), localStorage.getItem("theme.default")].find((n) => THEMES[n]) || "midnight";
export const T = { ...THEMES[themeName] };
if (/^#[0-9a-f]{6}$/i.test(localStorage.getItem("theme.accent") || "")) T.accent = localStorage.getItem("theme.accent");
// A color part of the way from one to another.
export function mix(from, to, part) {
  const ch = (hex, i) => parseInt(hex.slice(1 + i * 2, 3 + i * 2), 16);
  return "#" + [0, 1, 2].map((i) => Math.round(ch(from, i) + (ch(to, i) - ch(from, i)) * part).toString(16).padStart(2, "0")).join("");
}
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
  if (was[1] !== (accent || "") || (!localStorage.getItem("theme") && THEMES[name || "midnight"] && (name || "midnight") !== themeName)) location.reload();
}
