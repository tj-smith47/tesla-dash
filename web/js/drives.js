import { NEAR_METERS, state, SHARED, sum } from "./core.js";
import { perDistance } from "./units.js";

// What to call a spot: the user's name for it, else its street address
// without the city, else its coordinates.
export function title(e) { return e.name || (e.address ? e.address.split(", ")[0] : "") || e.lat.toFixed(4) + ", " + e.lon.toFixed(4); }
export function apart(a, b) {
  const rad = Math.PI / 180, dLat = (b.lat - a.lat) * rad, dLon = (b.lon - a.lon) * rad;
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(a.lat * rad) * Math.cos(b.lat * rad) * Math.sin(dLon / 2) ** 2;
  return 12742000 * Math.asin(Math.sqrt(h));
}
// Whether two spots are one place. Most pairs are far apart, and 0.002
// degrees of latitude, 222 m, rules those out cheaply.
export function near(a, b) { return Math.abs(a.lat - b.lat) < 0.002 && apart(a, b) <= NEAR_METERS; }

// Who drove, which is worth saying only when more than one person drives.
export function driverOf(d) { return state.drivers.length > 1 ? d.driver : ""; }

export function meters(drives) { return sum(drives, (d) => d.meters); }
export function seconds(d) { return (new Date(d.end) - new Date(d.start)) / 1000; }
export function estimated(d) { return d.track.some((p) => p[3] & 1); }
// The share the car drove itself, over drives it actually reported: an
// estimated route says nothing about who was driving.
export function selfShare(drives) {
  const known = drives.filter((d) => !estimated(d)), m = meters(known), self = sum(known, (d) => d.selfDrivenMeters);
  return m ? { share: Math.round((self / m) * 100), meters: self } : { share: 0, meters: 0 };
}
// Energy per mile over the drives whose energy use is known.
export function efficiency(drives) {
  const known = drives.filter((d) => d.energyUsed && d.meters > 800), m = meters(known);
  return m ? perDistance(sum(known, (d) => d.energyUsed), m) : "";
}

// Home is the saved place marked as home. Trips are counted from it.
export function isHome(end) { return !!end.home; }
// A trip runs from Home to Home: it starts with the drive that leaves Home
// and ends with the drive that returns. Without a place called Home there
// is nothing to count from, and the drives come back as one run.
export function tripsOf(d) {
  const grouped = d.some((x) => isHome(x.from) || isHome(x.to));
  const trips = [];
  for (const x of d) {
    const open = trips[trips.length - 1];
    if (grouped && open && !isHome(open[open.length - 1].to)) open.push(x); else if (grouped || !open) trips.push([x]); else open.push(x);
  }
  return { grouped, trips };
}

// The drives drawn when nothing is selected. A chosen day or range shows
// all of its drives. The landing view shows the trip the car is out on, and
// nothing but the car once it is back home.
export function shown() {
  // The plan is about the road ahead. Drives already made would lie under it,
  // often on the same roads and in the same color.
  if (!SHARED && state.tab === "plan") return [];
  if (SHARED || state.range !== "recent") return state.drives;
  const now = state.now;
  if (!now || (now.home && !now.driving)) return [];
  const { trips } = tripsOf(state.drives);
  return trips[trips.length - 1] || [];
}
