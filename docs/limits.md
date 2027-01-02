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
- One time zone, `TZ`, is used for every car and the whole history. After a move, or for
  a drive in another zone, days and the evening reminder follow `TZ` and not the place.
- Addresses are written the US way: the house number before the street, then city and
  state. The country is left out only in the US. In search, abbreviations such as "Ave"
  and the names of states are those of the US and Canada.
- Addresses and search results are asked for in the site's language. A language that
  Photon's index does not hold, such as Dutch or Chinese, gets English. An address that
  was looked up before keeps the language it had.
- Search looks for shops and streets within 160 km of the car, or on the part of the map
  you see. Add the town to what you type to find one farther away.
- A drive ends when the car is put in park or stays within 75 m for 5 minutes. At the
  navigation's destination 1 minute is enough. A very long queue can therefore split a
  drive in two.
- Trip plans assume 270 Wh per mile (168 per km) until the car has a figure of its own,
  and 100 kW on average at a Supercharger. Charging times are rough.
- At most 8 drivers can be named.
- The estimate of Tesla's bill uses Tesla's prices in US dollars. See
  [Tesla usage](configuration.md#tesla-usage).
- Release notes are shown for the current software version only.

[Back to the README](../README.md)
