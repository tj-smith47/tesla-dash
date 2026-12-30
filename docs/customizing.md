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

Five themes are included, and the map is recolored to match the one in use. Settings
has a color editor that saves a sixth, your own, for every device. A theme is ten
colors in the `THEMES` table in `web/js/theme.js`. To add one, add an entry there and
its name to each file in `web/lang/`.

```js
ember: { name: t("theme.ember"), bg: "#120b09", panel: "#1b110e", row: "#2a1a15", line: "#43291f",
         text: "#f7ebe4", dim: "#bd9d8d", accent: "#ff7a45", live: "#ffd166", ink: "#1a0a04", warn: "#ffd166" },
```

The car is drawn in its own shape for Model S, 3, X, Y and Cybertruck, chosen from the
model the car reports, in the paint color it reports. The shapes are the `CARS` table in
`web/js/now.js`.

[Back to the README](../README.md)
