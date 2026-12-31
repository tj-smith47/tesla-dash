# Languages and themes

## Languages

The site is available in English, Simplified Chinese, German, French and Dutch. It follows the
browser's language until one is chosen in Settings. Notifications and other text the
server writes are in the chosen language, and in English until then.

Each language is one file, `web/lang/<code>.json`. To add one, copy `en.json` to the new
language's code (`es.json`, `pt-BR.json`) and translate the values:

```json
"lang.name": "Español",
"car.pattern": "\\b[Ee]l coche\\b",
"clock.layout": "15:04",
"count.drives.one": "{n} viaje",
"count.drives.other": "{n} viajes"
```

- Keep every key and every `{placeholder}`. `task test` lists what is missing.
- `lang.name` is the language's own name, as the chooser in Settings lists it.
- `car.pattern` is a regular expression for "the car" in your texts. The car's name
  takes its place in notifications.
- `clock.layout` is three in the afternoon as a Go time layout: `15:04` or `3:04 PM`.
- A key ending in `.one` or `.other` is a plural form. Leave out `.one` if the language
  has a single form.

The files other than English were translated by machine. Corrections are welcome.

## Themes and car drawings

The themes are Tesla's paint colors since 2021, and the map is recolored to match the
one in use. A device that has not picked one starts on the paint nearest the car's own.
Settings has a color editor that saves one more, your own, for every device.

Each paint theme is one line in the `PAINTS` table in `web/js/theme.js`: its name and
the paint as a `#rrggbb`. The ten colors of the theme are worked out from that.

```js
"ultra-red": ["Ultra Red", "#d51f30", "#ffd166"],
```

The optional third color is for live things, such as the car's marker, where the usual
teal would sit too close to the paint.

The car is drawn in its own shape for Model S, 3, X, Y and Cybertruck, chosen from the
model the car reports, in the paint color it reports. The shapes are the `CARS` table in
`web/js/now.js`.

[Back to the README](../README.md)
