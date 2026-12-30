import { $, ask, json, reason, state } from "./core.js";
import { t } from "./lang.js";
import { say, switchRow } from "./ui.js";
import { refreshVitals } from "./vitals.js";

// Sends one command to the car and reports the outcome in a status line.
export async function command(status, body, done, url = "api/command") {
  say(status, t("common.sending"));
  try {
    await ask(url, json("POST", body));
    say(status, done);
    setTimeout(refreshVitals, 5000);
    return true;
  } catch (err) {
    say(status, reason(err, 140), true);
    return false;
  }
}

// A switch that moves once the car has taken its command. send gives the
// command for the wanted position, or nothing to leave the switch alone.
export function commandSwitch(status, label, on, send) {
  return switchRow(label, on, async (want) => {
    const body = send(want);
    if (body && await command(status, body, want ? t("switch.on", { name: label }) : t("switch.off", { name: label }))) return want;
  });
}

// After a destination goes to the car, a trip is about to start: ask once
// whether to start climate too. Nothing is asked when it already runs or
// the car is being driven.
export function offerClimate(status, sent) {
  if (state.climateOn || (state.now && state.now.driving)) return;
  const ask = $("ask-climate");
  ask.returnValue = "no";
  ask.addEventListener("close", () => {
    if (ask.returnValue === "yes") command(status, { action: "climate_on" }, sent + " " + t("climate.isOn"));
  }, { once: true });
  ask.showModal();
}
