import { $, ask, json, reason, state } from "./core.js";
import { t } from "./lang.js";
import { chip, say, switchRow } from "./ui.js";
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

// One button for two opposite commands, saying what a press does now. isOn reads
// the car's readings. turnOn and turnOff are a label, a command, what to say once
// it is done and, for some, a question to ask first.
export function commandToggle(status, isOn, turnOn, turnOff, kind) {
  let sent, until = 0;
  const on = () => {
    const now = isOn(state.car || {});
    // The car reports a change some seconds after taking the command.
    return sent !== undefined && now !== sent && Date.now() < until ? sent : now;
  };
  const b = chip("", async () => {
    const want = !on(), [, body, done, question] = want ? turnOn : turnOff;
    if (question && !confirm(question)) return;
    if (!(await command(status, body, done))) return;
    sent = want;
    until = Date.now() + 30000;
    b.follow();
  }, kind);
  b.dataset.follows = "";
  b.follow = () => { b.textContent = (on() ? turnOff : turnOn)[0]; };
  b.follow();
  return b;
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
