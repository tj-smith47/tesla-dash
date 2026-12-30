import { $, state, startOfDay, addDays, bounds } from "./core.js";

// Units and currency, from the site's settings. They are kept on the device
// between visits so the first paint is right, and a change loads the page
// again.
export const U = { distance: "mi", temperature: "F", pressure: "psi", currency: "$" };
try { for (const [k, v] of Object.entries(JSON.parse(localStorage.getItem("prefs") || "{}"))) if (v) U[k] = v; } catch (err) { /* Defaults. */ }
export function sitePrefs(p) {
  state.prefs = p;
  const units = JSON.stringify({ distance: p.distance, temperature: p.temperature, pressure: p.pressure, currency: p.currency });
  const custom = p.themeCustom || "";
  const changed = units !== (localStorage.getItem("prefs") || "{}") || custom !== (localStorage.getItem("theme.custom") || "");
  localStorage.setItem("prefs", units);
  localStorage.setItem("theme.custom", custom);
  if (changed && !$("settings").open) location.reload();
}

const whole = new Intl.NumberFormat(undefined, { maximumFractionDigits: 0 });
const MILE = 1609.344;
export const km = () => U.distance === "km";
// miles takes meters, and roadMiles, far and fast the car's own miles and
// miles an hour.
export function miles(m) { const v = m / (km() ? 1000 : MILE); return (v < 10 ? v.toFixed(1) : Math.round(v)) + (km() ? " km" : " mi"); }
export function roadMiles(mi) { return miles(mi * MILE); }
export function far(mi) { return whole.format(km() ? mi * 1.609344 : mi) + (km() ? " km" : " mi"); }
export function fast(mph) { return Math.round(km() ? mph * 1.609344 : mph) + (km() ? " km/h" : " mph"); }
// The car reports tire pressure in bar and temperature in Celsius.
export function pressure(bar) { return U.pressure === "bar" ? bar.toFixed(1) + " bar" : U.pressure === "kPa" ? Math.round(bar * 100) + " kPa" : Math.round(bar * 14.5038) + " psi"; }
export function temperature(c) { return U.temperature === "C" ? Math.round(c * 2) / 2 + "°C" : Math.round(c * 9 / 5 + 32) + "°F"; }
export function perDistance(kWh, meters) { return Math.round(kWh * 1000 / (meters / (km() ? 1000 : MILE))) + (km() ? " Wh/km" : " Wh/mi"); }
export function kwh(v) { return (v < 10 ? v.toFixed(1) : whole.format(v)) + " kWh"; }
export function money(v) { return U.currency + v.toFixed(2); }
export function percent(v) { return Math.round(v) + "%"; }
export function duration(s) {
  const m = Math.max(1, Math.round(s / 60));
  if (m < 60) return m + " min";
  if (m < 1440) return Math.floor(m / 60) + " h " + (m % 60) + " min";
  return Math.floor(m / 1440) + " d " + Math.floor((m % 1440) / 60) + " h";
}
export function plural(n, word) { return n + " " + word + (n === 1 ? "" : "s"); }
// The parts that have something to say, on one line.
export function dots(...parts) { return parts.filter(Boolean).join(" · "); }

const fmtDay = new Intl.DateTimeFormat(undefined, { weekday: "long", month: "long", day: "numeric" });
const fmtShort = new Intl.DateTimeFormat(undefined, { month: "short", day: "numeric" });
const fmtMonth = new Intl.DateTimeFormat(undefined, { month: "long", year: "numeric" });
const fmtTime = new Intl.DateTimeFormat(undefined, { hour: "numeric", minute: "2-digit" });
const fmtDayShort = new Intl.DateTimeFormat(undefined, { weekday: "short", month: "short", day: "numeric" });

// Each takes a Date or whatever the server sends for one.
export function time(at) { return fmtTime.format(new Date(at)); }
export function date(at) { return fmtShort.format(new Date(at)); }
export function weekday(at) { return fmtDayShort.format(new Date(at)); }
export function dayLabel(at) {
  const today = startOfDay(new Date()), day = startOfDay(new Date(at));
  if (+day === +today) return "Today";
  if (+day === +addDays(today, -1)) return "Yesterday";
  return weekday(at);
}
export function dayTime(at) { return dayLabel(at) + " " + time(at); }
export function rangeLabel() {
  const [from, to] = bounds();
  if (state.range === "month") return fmtMonth.format(from);
  if (state.range === "day") return fmtDay.format(from);
  return date(from) + " – " + date(addDays(to, -1));
}
