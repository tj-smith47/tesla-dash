# Limits

- Tesla's stream does not report sleep reliably, so the car is counted as asleep when it
  has sent nothing for 20 minutes.
- A TeslaFi or TeslaMate import brings positions, drives, battery, range and
  temperatures. Charging sessions are not rebuilt from them.
- Routing covers the regions you build. Charging stops are Tesla Superchargers found in
  OpenStreetMap data.
- Tesla offers no live camera view, no access to saved favorites, and no way to read a
  multi-stop route back from the car, so tesla-dash has none of these.
- A multi-stop plan is sent one stop at a time, because Tesla's multi-stop command needs
  Google place ids.
- Release notes are shown for the current software version only.

[Back to the README](../README.md)
