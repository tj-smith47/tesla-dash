import { $, state, startOfDay, addDays, bounds } from "./core.js";
import { locale, t } from "./lang.js";

// Units and currency, from the site's settings. They are kept on the device
// between visits so the first paint is right, and a change loads the page
// again.
export const U = { distance: "mi", temperature: "F", pressure: "psi", currency: "$" };
try { for (const [k, v] of Object.entries(JSON.parse(localStorage.getItem("prefs") || "{}"))) if (v) U[k] = v; } catch (err) { /* Defaults. */ }
export function sitePrefs(p) {
  state.prefs = p;
  const units = JSON.stringify({ distance: p.distance, temperature: p.temperature, pressure: p.pressure, currency: p.currency });
  const custom = p.themeCustom || "", chosen = p.lang || "";
  const changed = units !== (localStorage.getItem("prefs") || "{}") || custom !== (localStorage.getItem("theme.custom") || "") || chosen !== (localStorage.getItem("lang") || "");
  localStorage.setItem("prefs", units);
  localStorage.setItem("theme.custom", custom);
  localStorage.setItem("lang", chosen);
  if (changed && !$("settings").open) location.reload();
}

const format = (options) => new Intl.NumberFormat(locale, options);
// A temperature just under zero rounds to 0, not to -0.
const whole = format({ maximumFractionDigits: 0, signDisplay: "negative" }), half = format({ maximumFractionDigits: 1, signDisplay: "negative" });
const tenth = format({ minimumFractionDigits: 1, maximumFractionDigits: 1 });
const share = format({ style: "percent" }), exactShare = format({ style: "percent", minimumFractionDigits: 1, maximumFractionDigits: 1 });
// The currency is the owner's own symbol, put where the language puts the euro.
const price = format({ style: "currency", currency: "EUR" });
// A figure with a decimal only while it is small.
export function figure(v) { return (v < 10 ? tenth : whole).format(v); }
const MILE = 1609.344;
export const km = () => U.distance === "km";
// miles takes meters, and roadMiles, far and fast the car's own miles and
// miles an hour.
export function miles(m) { const v = m / (km() ? 1000 : MILE); return figure(v) + (km() ? " km" : " mi"); }
export function roadMiles(mi) { return miles(mi * MILE); }
export function far(mi) { return whole.format(km() ? mi * 1.609344 : mi) + (km() ? " km" : " mi"); }
export function fast(mph) { return whole.format(km() ? mph * 1.609344 : mph) + (km() ? " km/h" : " mph"); }
// The car reports tire pressure in bar and temperature in Celsius.
export function pressure(bar) { return U.pressure === "bar" ? tenth.format(bar) + " bar" : U.pressure === "kPa" ? whole.format(bar * 100) + " kPa" : whole.format(bar * 14.5038) + " psi"; }
export function temperature(c) { return U.temperature === "C" ? half.format(Math.round(c * 2) / 2) + "°C" : whole.format(c * 9 / 5 + 32) + "°F"; }
export function perDistance(kWh, meters) { return whole.format(kWh * 1000 / (meters / (km() ? 1000 : MILE))) + (km() ? " Wh/km" : " Wh/mi"); }
export function moneyPerDistance(cost, meters) { return money(cost / (meters / (km() ? 1000 : MILE))) + (km() ? "/km" : "/mi"); }
export function kwh(v) { return figure(v) + " kWh"; }
export function money(v) { return price.formatToParts(v).map((p) => (p.type === "currency" ? U.currency : p.value)).join(""); }
export function percent(v, exact) { return (exact ? exactShare : share).format(v / 100); }
export function duration(s) {
  const m = Math.max(1, Math.round(s / 60));
  if (m < 60) return t("duration.minutes", { m });
  if (m < 1440) return t("duration.hours", { h: Math.floor(m / 60), m: m % 60 });
  return t("duration.days", { d: Math.floor(m / 1440), h: Math.floor((m % 1440) / 60) });
}
// The parts that have something to say, on one line.
export function dots(...parts) { return parts.filter(Boolean).join(" · "); }

const fmtDay = new Intl.DateTimeFormat(locale, { weekday: "long", month: "long", day: "numeric" });
const fmtShort = new Intl.DateTimeFormat(locale, { month: "short", day: "numeric" });
const fmtMonth = new Intl.DateTimeFormat(locale, { month: "long", year: "numeric" });
const fmtTime = new Intl.DateTimeFormat(locale, { hour: "numeric", minute: "2-digit" });
const fmtLetter = new Intl.DateTimeFormat(locale, { weekday: "narrow" });
const fmtDayShort = new Intl.DateTimeFormat(locale, { weekday: "short", month: "short", day: "numeric" });
const fmtNear = new Intl.RelativeTimeFormat(locale, { numeric: "auto" });

// Each takes a Date or whatever the server sends for one.
export function time(at) { return fmtTime.format(new Date(at)); }
export function date(at) { return fmtShort.format(new Date(at)); }
export function dayLetter(at) { return fmtLetter.format(at); }
export function dayName(at, style = "short") { return new Intl.DateTimeFormat(locale, { weekday: style }).format(at); }
export function weekday(at) { return fmtDayShort.format(new Date(at)); }
// A day as it reads inside a sentence, and dayLabel as it starts a line.
export function dayWords(at) {
  const today = startOfDay(new Date()), day = startOfDay(new Date(at));
  if (+day === +today) return fmtNear.format(0, "day");
  if (+day === +addDays(today, -1)) return fmtNear.format(-1, "day");
  return weekday(at);
}
export function dayLabel(at) { const day = dayWords(at); return day[0].toLocaleUpperCase(locale) + day.slice(1); }
export function dayTime(at) { return dayWords(at) + " " + time(at); }
export function rangeLabel() {
  const [from, to] = bounds();
  if (state.range === "month") return fmtMonth.format(from);
  if (state.range === "day") return fmtDay.format(from);
  return date(from) + " – " + date(addDays(to, -1));
}
