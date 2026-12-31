import { $, SHARED, page, state } from "./core.js";
import { load, render } from "./feed.js";
import { refreshNow } from "./now.js";
import "./overlays.js";
import { closePlace, openPlace } from "./place.js";
import { closePlayer, togglePlay } from "./playback.js";
import "./search.js";
import { refreshVitals } from "./vitals.js";

Object.assign(page, { openPlace, closePlace, load, render, refreshNow });

// On a phone the panel is a sheet with three heights: closed, open and
// full. The arrow closes and opens it; the handle steps through all three,
// by a tap or by a swipe up or down.
const HEIGHTS = [null, "", "full"];
function sheetHeight(step) {
  const side = $("side"), to = HEIGHTS[Math.max(0, Math.min(2, step))];
  if (to == null) side.removeAttribute("data-open"); else side.setAttribute("data-open", to);
  $("expand").setAttribute("aria-expanded", to != null);
}
const heightNow = () => HEIGHTS.indexOf($("side").getAttribute("data-open"));
$("expand").addEventListener("click", () => sheetHeight(heightNow() ? 0 : 1));
let pressedAt = null;
$("sheet-handle").addEventListener("pointerdown", (e) => { pressedAt = e.clientY; });
$("sheet-handle").addEventListener("pointerup", (e) => {
  if (pressedAt == null) return;
  const moved = e.clientY - pressedAt, at = heightNow();
  pressedAt = null;
  // A tap goes one taller, and from full back to closed.
  sheetHeight(moved < -24 ? at + 1 : moved > 24 ? at - 1 : at === 2 ? 0 : at + 1);
});

document.addEventListener("keydown", (e) => {
  if (e.target.closest("input, button, textarea")) return;
  if (e.key === " " && !$("player").hidden) { e.preventDefault(); togglePlay(); }
  if (e.key === "Escape") state.place ? closePlace() : closePlayer();
});

// The side panel can be dragged wider, and the width is kept on the device.
{
  const grip = $("grip"), root = document.documentElement;
  const set = (w, keep) => {
    w = Math.round(Math.max(320, Math.min(w, 760, innerWidth - 420)));
    root.style.setProperty("--side", w + "px");
    if (keep) localStorage.setItem("side.width", w);
  };
  const reset = () => { root.style.removeProperty("--side"); localStorage.removeItem("side.width"); };
  const kept = +localStorage.getItem("side.width");
  if (kept) set(kept);
  grip.addEventListener("pointerdown", (e) => {
    e.preventDefault();
    grip.setPointerCapture(e.pointerId);
    grip.classList.add("dragging");
    const left = $("side").getBoundingClientRect().left;
    const move = (ev) => set(ev.clientX - left);
    const done = (ev) => {
      set(ev.clientX - left, true);
      grip.classList.remove("dragging");
      grip.removeEventListener("pointermove", move);
    };
    grip.addEventListener("pointermove", move);
    grip.addEventListener("pointerup", done, { once: true });
    grip.addEventListener("pointercancel", () => { grip.classList.remove("dragging"); grip.removeEventListener("pointermove", move); }, { once: true });
  });
  grip.addEventListener("dblclick", reset);
  grip.addEventListener("keydown", (e) => {
    const step = { ArrowLeft: -16, ArrowRight: 16 }[e.key];
    if (step) set($("side").getBoundingClientRect().width + step, true);
    if (e.key === "Home") reset();
  });
}

if (SHARED) load();
else {
  refreshVitals();
  setInterval(refreshVitals, 60000);
  refreshNow().then(() => {
    // Parked at home there is no trip to follow, so the car itself leads.
    if (state.now && state.now.home && !state.now.driving) document.querySelector('.tabs [data-tab="car"]').click();
    load();
  });
  // The car reports its position every few seconds while it moves.
  setInterval(refreshNow, 10000);
}
