import { getJSON, reason, state } from "./core.js";
import { command } from "./command.js";
import { t } from "./lang.js";
import { chip, chipRow, closeSheet, el, empty, inputRow, more, openSheet, rowButton, say, segments, statusLine, switchRow } from "./ui.js";
import { dayLetter, dayName, dots, time } from "./units.js";

// Both kinds of schedule, as last read from the car. They come in one read,
// and are kept while the page is open because reading them can wake the car.
let read = null;

const DAYS = ["SUN", "MON", "TUES", "WED", "THURS", "FRI", "SAT"];
// Any Sunday; the days and times shown are formatted from it.
const day = (i, minutes = 0) => new Date(2023, 0, 1 + i, 0, minutes);
const clock = (minutes) => time(day(0, minutes));

function daysText(days) {
  if (days.length === 7) return t("schedule.everyDay");
  if (days.length === 5 && !days.includes("SUN") && !days.includes("SAT")) return t("schedule.weekdays");
  return days.map((d) => dayName(day(DAYS.indexOf(d)))).join(", ");
}
function timesText(s) {
  if (s.ready != null) return t("schedule.ready", { time: clock(s.ready) });
  if (s.start != null && s.end != null) return clock(s.start) + " – " + clock(s.end);
  return s.start != null ? t("schedule.from", { time: clock(s.start) }) : t("schedule.until", { time: clock(s.end) });
}

// The car's schedules of one kind, "charge" or "precondition", folded away
// under a title, with everything to add, change and remove them.
export function schedules(kind, title) {
  const status = statusLine(), list = el(`<div></div>`);
  const times = kind === "charge" ? [["start", t("schedule.start")], ["end", t("schedule.end")]] : [["ready", t("schedule.readyAt")]];

  const send = (s, done, to = status) => command(to, { action: kind + "_schedule", id: s.id, on: s.on, once: s.once, days: s.days, lat: s.lat, lon: s.lon, start: s.start, end: s.end, minutes: s.ready }, done);
  const load = async (done = "") => {
    say(status, t("plan.asking"));
    try {
      read = await getJSON("api/schedules");
      say(status, done);
      draw();
    } catch (err) { say(status, reason(err, 140), true); }
  };

  const line = (s) => {
    const name = timesText(s);
    const node = switchRow(name, s.on, async (on) => { if (await send({ ...s, on }, t("common.saved"))) return s.on = on; });
    node.firstChild.replaceWith(rowButton(() => edit(s), name, dots(daysText(s.days), s.once && t("schedule.once"), s.place)));
    return node;
  };

  // A schedule is added and changed in the dialog, which reports there.
  const edit = (s) => {
    const note = statusLine();
    openSheet(s.id ? timesText(s) : t("schedule.add"), editor(s, note), note);
  };
  const editor = (s, note) => {
    const next = { ...s, days: [...s.days] };
    const days = segments(DAYS.map((d, i) => [d, dayLetter(day(i))]), null, (d) => {
      next.days = next.days.includes(d) ? next.days.filter((x) => x !== d) : [...next.days, d];
      mark();
    }, t("schedule.days"));
    const mark = () => [...days.children].forEach((b, i) => b.setAttribute("aria-pressed", next.days.includes(DAYS[i])));
    [...days.children].forEach((b, i) => b.setAttribute("aria-label", dayName(day(i), "long")));
    mark();
    const inputs = times.map(([key, label]) => {
      const at = next[key] == null ? "" : [Math.floor(next[key] / 60), next[key] % 60].map((n) => String(n).padStart(2, "0")).join(":");
      return inputRow(label, { type: "time", id: kind + "-" + key, value: at }, async (v) => {
        const [h, m] = v.split(":").map(Number);
        next[key] = v ? h * 60 + m : undefined;
      });
    });
    const save = async () => {
      if (!next.days.length || times.every(([key]) => next[key] == null)) return say(note, t("schedule.incomplete"), true);
      if (!next.lat && !next.lon) return say(note, t("now.noPosition"), true);
      if (!(await send(next, t("common.saved"), note))) return;
      closeSheet();
      // The car numbers a new schedule itself, so the list is read again.
      load(t("common.saved"));
    };
    const remove = async () => {
      if (!(await command(note, { action: kind + "_schedule_remove", id: s.id }, t("label.removed")))) return;
      closeSheet();
      say(status, t("label.removed"));
      read[kind] = read[kind].filter((x) => x !== s);
      draw();
    };
    return el(`<div class="schedule-edit"></div>`, days, ...inputs,
      switchRow(t("schedule.once"), next.once, async (on) => next.once = on),
      ...(s.id ? [] : [empty(t("schedule.here"))]),
      chipRow([chip(t("common.save"), save, "primary"), chip(t("common.cancel"), closeSheet), ...(s.id ? [chip(t("common.delete"), remove)] : [])]));
  };

  const add = () => {
    const { lat, lon } = state.now || {};
    edit({ on: true, once: false, days: [...DAYS], lat, lon });
  };
  const draw = () => {
    const rows = read ? read[kind].map(line) : [];
    list.replaceChildren(...(read && !rows.length ? [empty(t("schedule.none"))] : rows));
  };
  draw();
  return more(title, list, chipRow([chip(t("schedule.load"), () => load()), chip(t("schedule.add"), add)]), status);
}
