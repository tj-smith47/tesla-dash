# tesla-dash

A self-hosted site for one Tesla: where it is, where it has been, how it charged, and a
few controls. It reads the car's own telemetry stream, keeps the history in your
database, and draws it on a map whose tiles, addresses, routes and business listings
all come from your own servers. A position is never sent to a third party to be
looked up.

The site takes its title from the name you gave the car, and shows the car's model and
paint color as the car reports them.

## What it adds to the Tesla app

The Tesla app shows the car as it is now. This keeps what happened and lets you work
with it from any browser.

| | In the Tesla app | Here |
|---|---|---|
| Drive history | None | Every drive on the map, replayable, with speed and battery graphs and the share driven by Full Self-Driving |
| Trips | None | Drives grouped into home-to-home trips, with totals by day, week, month or any range |
| Places | Home, Work, favorites | Any place named, every visit to it listed, arrival and departure alerts to your own webhook |
| Charging history | Recent sessions | Every session with energy, power and where it happened |
| Charging curve | Only while it charges | Power against battery level for every recorded session |
| Parked drain | None | Percent lost per day while parked |
| Battery health | None | The range and energy a full pack holds, day by day |
| Energy use | A per-trip figure in the car | Energy per mile by outside temperature and by speed, over every drive |
| Charging cost | Supercharger receipts | Every session costed: Tesla's billed amount where it billed one, else an estimate (marked ~) at your price, with a price of its own for any place, and Tesla's PDF receipts to download |
| How the week went | None | Hours driving, charging, awake and asleep |
| Sentry | A notification | A list of every time Sentry noticed something or the alarm went off, and where |
| Software | The current version | Every version the car has run, with dates, and the release notes of the current one |
| Alerts | On the car's screen | The car's recent alerts with Tesla's advice |
| Doors, windows, belts | Open or closed | Each door, window and belt by itself, kept with the other readings |
| Temperatures and energy | Cabin and outside | Battery pack and motor temperatures, and the energy used over the car's life |
| Notifications | Fixed set | Your pick, to your own webhook: alarm, left unlocked away from home, not plugged in at home by evening, update ready, low tire, arrivals and departures per place |
| Trip planning | One route at a time | Multi-stop plans saved for reuse, charging stops added when a leg outruns the range, each stop sent as the car parks at the one before |
| Leaving on time | Scheduled departure in the car | A departure time on a plan: the cabin starts 30 minutes ahead and the first stop is on the screen |
| Automatic navigation | Replaces what you sent | A destination the car swaps out as you get in is sent once more |
| Sharing | Live trip sharing | A link to chosen past drives, good for seven days, no login |
| Export | None | Any drive as GPX, and everything as one backup file that restores into a new installation |
| History from elsewhere | None | Brings in a TeslaFi export or TeslaMate's positions table |
| Home Assistant | Not connected | Each car appears as a device, through MQTT discovery |
| Several cars | One at a time | One site, a chooser beside the name, each car with its own history and plan |
| Search | Tesla's servers | Answered at home from OpenStreetMap and Overture Maps |
| Where the data lives | Tesla | Your database |

The everyday controls are here too, so a second app is not needed: climate, seats,
defrost, sentry, locks, trunks, windows, lights and horn, charge limit, current and
schedules, media, car name, valet and guest mode, speed limit, software update install,
sending a destination. Each control shows only when the Tesla login in use is allowed to do it:

| Granted scope | Controls shown |
|---|---|
| `vehicle_cmds` | Send to car, trip sending |
| `vehicle_cmds` with the command proxy | Climate and its schedules, seats, defrost, sentry, locks, trunks, windows, media, car name, valet, guest and PIN modes, speed limit, HomeLink, remote start, software updates |
| `vehicle_charging_cmds` or `vehicle_cmds`, with the command proxy | Charge limit, current, schedules, start and stop |
| none, or no sender | A read-only site |

## How it fits together

```
 car ──► Tesla fleet-telemetry ──► MQTT ──► tesla-dash ──► Postgres
                                              │
              browser ◄───────────────────────┤
                                              ├──► Photon        addresses, towns        (OpenStreetMap)
                                              ├──► OSRM          routes, drive times     (OpenStreetMap)
                                              ├──► businesses    table in Postgres       (Overture Maps)
                                              └──► tesla-dash sender ──► Tesla Fleet API ──► car
                                                        └── vehicle-command proxy signs commands
```

One binary runs in two modes:

```bash
tesla-dash          # the site and the recorder, on :8080
tesla-dash sender   # holds the Tesla login; sends destinations and commands, on :8081
```

The sender is separate so that the pod serving the site holds no Tesla credentials.
Everything except Postgres, MQTT and the recorder is optional: without the geocoder
stops show as coordinates, without the router there are no drive times, and without
the sender the site is read-only.

## What you need

- A Tesla on a recent software version, and a Tesla developer account with a Fleet API app.
- [Tesla fleet-telemetry](https://github.com/teslamotors/fleet-telemetry) running at a
  public hostname and publishing to an MQTT broker. Setting this up is most of the
  work, and Tesla's guide covers it. `deploy/telemetry-fields.json` lists the fields
  tesla-dash reads, to use in your telemetry configuration. A car that was set up with
  an earlier list needs the new one sent to it before doors, windows, belts, media and
  pack and motor temperatures show.
- Postgres 13 or newer. tesla-dash creates its own tables.
- For sending and controls: the scopes `vehicle_cmds` and `vehicle_charging_cmds` on top
  of `vehicle_device_data` and `vehicle_location`, and the car paired with your app's
  virtual key.
- Somewhere to run containers. The examples are for Kubernetes.

## Settings

The site and recorder (`tesla-dash`):

| Variable | Required | Meaning |
|---|---|---|
| `VIN` | yes | The car's VIN, which names its MQTT topics. Several cars: VINs separated by commas, the first being the one shown by default |
| `DATABASE_URL` | yes | Postgres connection string |
| `MQTT_URL`, `MQTT_USER`, `MQTT_PASSWORD` | yes | The broker fleet-telemetry publishes to |
| `TILES_DIR` | yes | Where downloaded map tiles are kept |
| `TILES_SOURCE` | no | Where tiles are downloaded from. Default: Protomaps daily builds |
| `TILES_COVER` | no | `west,south,east,north` to hold at street level from the start. Elsewhere the map follows the car |
| `GEOCODER_URL` | no | A Photon server |
| `ROUTER_URL` | no | An OSRM server |
| `SENDER_URL` | no | The sender, to enable sending and controls |
| `ALERT_URL` | no | Where notifications are posted. See Notifications |
| `ALERT_TOPIC` | no | The ntfy topic, when `ALERT_URL` is an ntfy server |
| `PUBLIC_URL` | no | The site's own address, for links in on-my-way messages |
| `PASSWORD` | no | Makes the site ask for this password. Unset, the site has no login and must sit behind your own |
| `HASS_DISCOVERY` | no | Any value makes each car appear in Home Assistant through MQTT discovery. The broker user needs to write to `homeassistant/#`, and Home Assistant must use the same broker |
| `HASS_DISCOVERY_PREFIX` | no | The discovery prefix, when Home Assistant is not using `homeassistant` |
| `PLUG_REMINDER_HOUR` | no | The hour, 0 to 23, after which a car at home and unplugged is worth a notification. Default `21` |
| `TZ` | no | The time zone for that hour and for daily figures |
| `CAR_MODEL`, `CAR_COLOR` | no | Override the model label and the `#rrggbb` the car is drawn in. Default: read from the car |
| `THEME` | no | The default theme: `midnight`, `graphite`, `ember`, `forest` or `daylight`. Each device can pick its own from the layers button |
| `THEME_ACCENT` | no | A `#rrggbb` that replaces the theme's accent color |

The sender (`tesla-dash sender`):

| Variable | Required | Meaning |
|---|---|---|
| `VIN` | yes | The same VIN, or list of VINs, as the site |
| `TESLA_CLIENT_ID` | yes | Your Fleet API app's client id |
| `TESLA_REFRESH_TOKEN` | yes | From one sign-in. Renewed and kept in `STATE_DIR` from then on |
| `STATE_DIR` | yes | A directory that survives restarts |
| `TESLA_API` | no | Fleet API address for your region. Default: North America |
| `TESLA_TOKEN_URL` | no | Default: Tesla's token endpoint |
| `COMMAND_API`, `COMMAND_CA` | no | Tesla's vehicle-command proxy and its certificate. Without them only navigation can be sent |

The businesses loader (`places/`):

| Variable | Required | Meaning |
|---|---|---|
| `DATABASE_URL` | yes | The same database |
| `PLACES_BOXES` | yes | Areas to load as `west,south,east,north`, separated by `;`. Boxes must not overlap |
| `PLACES_MIN_CONFIDENCE` | no | Overture's confidence below which a place is left out. Default `0.5` |

The language, units, the currency and price of a kWh, the theme and which notifications are sent are
set on the site itself, under the settings button. A new installation is walked through
them once.

## Notifications

Which notifications are sent is chosen in Settings, and arrivals and departures are
switched on per place. Where they go is one address, `ALERT_URL`. The site posts this to
it:

```json
{"title": "Tesla Dash", "message": "Rosie has been unlocked for 10 minutes, away from home.", "body": "(the same text)", "topic": "(ALERT_TOPIC, when set)"}
```

That one shape is read by the usual receivers without glue in between:

| Receiver | `ALERT_URL` | Notes |
|---|---|---|
| ntfy | `https://ntfy.example.com/` | Set `ALERT_TOPIC`. Phone apps for iOS and Android |
| Apprise API | `http://apprise:8000/notify/<key>` | Fans out to Pushover, Telegram, Discord, Slack, email and a hundred more |
| Home Assistant | `https://ha.example.com/api/webhook/<id>` | An automation with a webhook trigger; the text is `trigger.json.message` |
| n8n, Node-RED, anything else | Its webhook address | Reads `message` |

### On my way

Settings also holds messages for other people: "when the car leaves Work headed Home,
tell Sam". Each has its own address, in the same form as `ALERT_URL`, so each person can
have their own ntfy topic or Apprise key. The message is sent once, at the start of the
drive, with the car's expected arrival. With `PUBLIC_URL` set to the site's address, a
message can carry a link that shows the drive live until an hour after the car is due.

## Themes and car drawings

Five presets ship, and the map is recolored to match whichever is in use. Settings has
a color editor that saves a sixth, your own, for every device. A preset is ten colors
in the `THEMES` table in `web/js/theme.js`; add an entry there, and its name to each
file in `web/lang/`, to ship another.

```js
ember: { name: t("theme.ember"), bg: "#120b09", panel: "#1b110e", row: "#2a1a15", line: "#43291f",
         text: "#f7ebe4", dim: "#bd9d8d", accent: "#ff7a45", live: "#ffd166", ink: "#1a0a04", warn: "#ffd166" },
```

The car is drawn in its own shape for Model S, 3, X, Y and Cybertruck, chosen from the
model the car reports, in the paint color it reports. The shapes are the `CARS` table in
`web/js/now.js`.

## Languages

The site ships in English, Simplified Chinese, German, French and Dutch. It follows the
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

## Running it with Docker Compose

`deploy/compose/` runs the site, Postgres, the MQTT broker and Tesla's telemetry
server, with the sender and command proxy behind a profile.

```bash
cd deploy/compose
cp .env.example .env        # VIN, a database password, your time zone
docker compose up -d        # the site is on 127.0.0.1:8080
docker compose --profile controls up -d   # with commands
```

The telemetry server needs the certificate for the public name your car connects to,
as `certs/tls.crt` and `certs/tls.key`; Tesla's fleet-telemetry guide covers issuing it
and pointing the car at it. Photon and OSRM are optional and are given by address in
`.env`.

## Running it on Kubernetes

`deploy/kubernetes/` is a working example to adapt: the site, the sender, Photon, OSRM
and the monthly businesses load, each with a network policy.

```bash
# 1. Build and push the three images to your registry.
echo "REGISTRY=registry.example.com" > .env
task image          # prints REGISTRY/tesla-dash:TAG
task places-image   # prints REGISTRY/tesla-dash-places:TAG
docker build -t registry.example.com/tesla-dash-photon:1.3.0 photon && docker push registry.example.com/tesla-dash-photon:1.3.0

# 2. Put those image names in deploy/kubernetes/*.yaml in place of REGISTRY/...:TAG.

# 3. Fill in the secrets.
cp deploy/kubernetes/secrets.example.yaml deploy/kubernetes/secrets.yaml

# 4. Apply.
kubectl apply -k deploy/kubernetes

# 5. Give the router its roads (needs docker and about 9 GB of memory, once).
deploy/router-data.sh us/washington us/oregon

# 6. Load businesses now instead of waiting for the monthly run.
kubectl -n tesla-dash create job --from=cronjob/tesla-dash-places tesla-dash-places-now
```

Things to change for your cluster:

- The network policies select Postgres by `app: postgres` and the broker by `app: mqtt`.
- `PLACES_BOXES` in `places.yaml` and `TILES_COVER` in `deployment.yaml` hold example areas.
- Photon downloads a North America index (about 16 GB) on first start. Set `INDEX_URL`
  for another region.
- There is no Ingress in the example. See the next section before adding one.

## Access and privacy

Anyone who can reach the site can see where the car is and, with the sender configured,
unlock it, send it destinations and change its charging. Do not expose it bare. There
are two ways to guard it:

- **Set `PASSWORD`.** The site then asks for that one password and keeps a device
  signed in for 30 days. Enough for a household, with nothing else to run.
- **Put it behind your own sign-in** and leave `PASSWORD` unset: Authentik, Authelia,
  oauth2-proxy, Tailscale or a VPN. Better when you already run one, or want separate
  accounts.

The one exception by design is `/s/`: share links, which show a fixed range of past
drives to anyone holding the 48-character link until it expires. If you front the site
with a login, let `/s/` through without one, ideally with a rate limit.

The site only accepts changes from its own origin, so a page on another site cannot
send commands through a signed-in browser.

What leaves your network:

| To | What | Why |
|---|---|---|
| Tesla | Destinations and commands you send | They are relayed to the car |
| Protomaps | Requests for map tile ranges | Tiles for areas the car visits are downloaded once and kept |
| Geofabrik, Overture, Photon's index host | Downloads of whole regions | The data is then searched locally |

Searches, address lookups and routes are all answered at home.

## Limits

- Asleep time is inferred from silence, since Tesla's stream has no dependable signal
  for it.
- A TeslaFi or TeslaMate import brings positions, drives, battery, range and
  temperatures. Charging sessions are not rebuilt from them.
- Routing covers the regions you build. Charging stops are Tesla Superchargers found in
  OpenStreetMap data.
- Tesla offers no live camera view, no access to saved favorites, and no way to read a
  multi-stop route back from the car, so neither does this.

## Development

```bash
task test    # go vet and go test
task build
```

The page is plain HTML, CSS and JavaScript in `web/`, embedded in the binary. There is
no build step for it.

## License

MIT. See `LICENSE`, and `THIRD_PARTY.md` for the bundled libraries and the map data.

This project is not affiliated with or endorsed by Tesla. Tesla, Model 3, Supercharger
and related names are trademarks of Tesla, Inc.
