import { BASE } from "./core.js";

// The page's words come from lang/<code>.json. Every other module imports this
// one, so nothing renders before they are loaded.
const get = (name) => fetch(BASE + "lang/" + name + ".json").then((r) => r.json());
export const LANGUAGES = await get("index");

// Two tags are the same language when they are written in the same script, so
// zh-CN reads zh-Hans and zh-TW does not. A tag Intl cannot read matches none.
function kin(tag) {
  try { const l = new Intl.Locale(tag).maximize(); return l.language + l.script; } catch (err) { return ""; }
}
const shipped = (tag) => (LANGUAGES[tag] ? tag : Object.keys(LANGUAGES).find((code) => kin(code) === kin(tag)));
// The site's setting, kept on the device by sitePrefs, else the browser's
// language, else English.
const saved = localStorage.getItem("lang");
export const lang = LANGUAGES[saved] ? saved : navigator.languages.map(shipped).find(Boolean) || "en";
// The browser's own variant of the language keeps its habits, such as the
// 24-hour clock of en-GB.
export const locale = navigator.languages.find((tag) => shipped(tag) === lang) || lang;

const words = await get(lang);
const plurals = new Intl.PluralRules(locale), number = new Intl.NumberFormat(locale);
// The text for a key with its {placeholders} filled in. A key that counts
// something has one entry per plural form and picks by {n}.
export function t(key, vars = {}) {
  const text = words[key] ?? words[key + "." + plurals.select(vars.n)] ?? words[key + ".other"] ?? key;
  return text.replace(/\{(\w+)\}/g, (all, name) => (name in vars ? (typeof vars[name] === "number" ? number.format(vars[name]) : vars[name]) : all));
}

document.documentElement.lang = lang;
for (const e of document.querySelectorAll("[data-t]")) e.append(t(e.dataset.t));
for (const attr of ["aria-label", "title", "placeholder"]) for (const e of document.querySelectorAll(`[data-${attr}]`)) e.setAttribute(attr, t(e.getAttribute("data-" + attr)));
