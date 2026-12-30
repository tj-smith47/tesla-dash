# tesla-dash

A self-hosted site for your Tesla: where it is, where it has been, how it charged, and
the controls you use every day. It reads the car's own telemetry stream, keeps the
history in your database, and draws it on a map. Map tiles, addresses, routes and
business listings are all served from your own machines, so the car's position is not
sent to anyone else to be looked up.

![The Activity tab: a week of drives drawn on the map, with the trip list beside it](docs/screenshot.png)

The screenshot uses made-up drives.

The site takes its title from the name you gave the car, and shows the car's model and
paint color as the car reports them. One site can hold several cars.

## What it adds to the Tesla app

The Tesla app shows the car as it is now. tesla-dash keeps the history and lets you use
it from any browser.

**Drives and places**

| | In the Tesla app | Here |
|---|---|---|
| Drive history | None | Every drive on the map, with playback, speed and battery graphs, and the share driven by Full Self-Driving |
| Trips | None | Drives grouped into home-to-home trips, with totals by day, week, month or any range |
| Places | Home, Work, favorites | Any place named, with every visit listed |
| Sharing | Live trip sharing | A link to chosen past drives, good for seven days, no login |
| Search | Tesla's servers | Answered locally from OpenStreetMap and Overture Maps |

**Charging and battery**

| | In the Tesla app | Here |
|---|---|---|
| Charging history | Recent sessions | Every session with energy, power and place |
| Charging curve | Only while charging | Power against battery level for every recorded session |
| Charging cost | Supercharger receipts | A cost for every session: Tesla's billed amount where there is one, otherwise an estimate (marked ~) at your price. Places can have their own price. Tesla's PDF receipts can be downloaded |
| Battery health | None | The range and energy a full pack holds, day by day |
| Parked drain | None | Percent lost per day while parked |
| Energy use | A per-trip figure in the car | Energy per mile by outside temperature and by speed, over every drive |

**The car**

| | In the Tesla app | Here |
|---|---|---|
| Doors, windows, belts | Open or closed | Each door, window and belt, recorded with the other readings |
| Temperatures and energy | Cabin and outside | Battery pack and motor temperatures, and lifetime energy used |
| Alerts | On the car's screen | The car's recent alerts with Tesla's advice |
| Sentry | A notification | Every time Sentry noticed something or the alarm went off, and where |
| Software | The current version | Every version the car has run, with dates, and the current release notes |
| Time use | None | Hours driving, charging, awake and asleep each week |

**Planning and notifications**

| | In the Tesla app | Here |
|---|---|---|
| Trip planning | One route at a time | Multi-stop plans saved for reuse. Charging stops are added when a leg is longer than the range. Each stop is sent when the car parks at the one before |
| Leaving on time | Scheduled departure in the car | A departure time on a plan: the cabin starts 30 minutes ahead and the first stop is on the screen |
| Automatic navigation | Replaces what you sent | If the car swaps out your destination as you get in, it is sent once more |
| Notifications | Fixed set | Your choice, to your own webhook: alarm, left unlocked away from home, not plugged in at home by evening, update ready, low tire, arrivals and departures per place |
| On my way | None | A message to someone when a drive starts from one place or toward another, with the arrival time |

**Your data**

| | In the Tesla app | Here |
|---|---|---|
| Where the data lives | Tesla | Your database |
| Export | None | Any drive as GPX, and everything as one backup file that restores into a new installation |
| Import | None | A TeslaFi export or TeslaMate's positions table |
| Home Assistant | Not connected | Each car appears as a device, through MQTT discovery |
| Several cars | One at a time | A chooser beside the name; each car has its own history and plan |
| Languages | Tesla's list | English, Simplified Chinese, German, French and Dutch, and one file to add another |

### Controls

The everyday controls are included, so you do not need a second app:

- Climate, seats, defrost and climate schedules
- Locks, trunks, windows, lights, horn and Sentry
- Charge limit, charging current, charging schedules, start and stop
- Media, car name, valet and guest mode, PIN to drive, speed limit
- Software update install, and sending a destination

Each control is shown only when the Tesla login in use is allowed to do it:

| Granted scope | Controls shown |
|---|---|
| `vehicle_cmds` | Send to car, trip sending |
| `vehicle_cmds` with the command proxy | Climate and its schedules, seats, defrost, Sentry, locks, trunks, windows, media, car name, valet, guest and PIN modes, speed limit, HomeLink, remote start, software updates |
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
  public hostname and publishing to an MQTT broker. This is most of the setup work, and
  Tesla's guide covers it. Use the fields in `deploy/telemetry-fields.json` in your
  telemetry configuration. If the car was configured from an older copy of that file,
  send it the new one, or doors, windows, belts, media and the pack and motor
  temperatures will not show.
- Postgres 13 or newer. tesla-dash creates its own tables.
- For sending and controls: the scopes `vehicle_cmds` and `vehicle_charging_cmds` in
  addition to `vehicle_device_data` and `vehicle_location`, and the car paired with your
  app's virtual key.
- Docker Compose or Kubernetes. Examples for both are in `deploy/`.

## Running it with Docker Compose

`deploy/compose/` runs the site, Postgres, the MQTT broker and Tesla's telemetry
server. The sender and command proxy are in a separate profile, `controls`. Images are
published to `ghcr.io/tj-smith47/tesla-dash` on each release.

```bash
cd deploy/compose
cp .env.example .env        # VIN, a database password, your time zone
docker compose up -d        # the site is on 127.0.0.1:8080
docker compose --profile controls up -d   # with commands
```

The telemetry server needs the certificate for the public name your car connects to,
as `certs/tls.crt` and `certs/tls.key`; Tesla's fleet-telemetry guide covers issuing it
and pointing the car at it. Photon and OSRM are optional. Give their addresses in `.env` if you
run them.

## Running it on Kubernetes

`deploy/kubernetes/` is a working example to adapt: the site, the sender, Photon, OSRM
and the monthly businesses load, each with a network policy.

```bash
# 1. Build and push the three images to your registry, or skip this and use the
#    released ones: ghcr.io/tj-smith47/tesla-dash, tesla-dash-places, tesla-dash-photon.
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
unlock it, send it destinations and change its charging. Do not put it on the internet
without a login. There are two ways to add one:

- **Set `PASSWORD`.** The site then asks for that one password and keeps a device
  signed in for 30 days. Enough for a household, with nothing else to run.
- **Put it behind your own sign-in** and leave `PASSWORD` unset: Authentik, Authelia,
  oauth2-proxy, Tailscale or a VPN. Better when you already run one, or want separate
  accounts.

Share links under `/s/` are meant to work without a login. Each shows a fixed range of
past drives to anyone who has the 48-character link, until it expires. If you put the
site behind your own sign-in, let `/s/` through, ideally with a rate limit.

The site only accepts changes from its own origin, so a page on another site cannot
send commands through a signed-in browser.

What leaves your network:

| To | What | Why |
|---|---|---|
| Tesla | Destinations and commands you send | They are relayed to the car |
| Protomaps | Requests for map tile ranges | Tiles for areas the car visits are downloaded once and kept |
| Geofabrik, Overture, Photon's index host | Downloads of whole regions | The data is then searched locally |

Searches, address lookups and routes are answered on your own machines.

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
| `PLUG_REMINDER_HOUR` | no | The hour, 0 to 23, after which a car at home and unplugged triggers a notification. Default `21` |
| `TZ` | no | The time zone for that hour and for daily figures |
| `CAR_MODEL`, `CAR_COLOR` | no | Override the model label and the `#rrggbb` the car is drawn in. Default: read from the car |
| `THEME` | no | The default theme: `midnight`, `graphite`, `ember`, `forest` or `daylight`. Each device can pick its own in Settings |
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

The language, units, currency, price of a kWh, theme and notifications are set on the
site itself, under the settings button. A new installation shows these as setup pages
on the first visit.

## Notifications

Choose which notifications are sent in Settings. Arrivals and departures are switched
on per place. All of them are posted to one address, `ALERT_URL`, as JSON:

```json
{"title": "Tesla Dash", "message": "Rosie has been unlocked for 10 minutes, away from home.", "body": "(the same text)", "topic": "(ALERT_TOPIC, when set)"}
```

The common receivers accept that body as it is:

| Receiver | `ALERT_URL` | Notes |
|---|---|---|
| ntfy | `https://ntfy.example.com/` | Set `ALERT_TOPIC`. Phone apps for iOS and Android |
| Apprise API | `http://apprise:8000/notify/<key>` | Forwards to Pushover, Telegram, Discord, Slack, email and many others |
| Home Assistant | `https://ha.example.com/api/webhook/<id>` | An automation with a webhook trigger; the text is `trigger.json.message` |
| n8n, Node-RED, anything else | Its webhook address | Reads `message` |

### On my way

Settings also has messages for other people, for example "when the car leaves Work
headed Home, tell Sam". Each message has its own address, in the same form as
`ALERT_URL`, so each person can have their own ntfy topic or Apprise key. It is sent
once, at the start of the drive, with the car's expected arrival time. If `PUBLIC_URL`
is set, the message can include a link that shows the drive so far and works until an
hour after the car is due.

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

## Limits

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

## Development

```bash
task test    # go vet, go test, and a syntax check of the page's modules
task lint    # golangci-lint
task build
```

The page is plain HTML, CSS and JavaScript modules in `web/`, embedded in the binary.
It has no build step.

## License

MIT. See `LICENSE`, and `THIRD_PARTY.md` for the bundled libraries and the map data.

This project is not affiliated with or endorsed by Tesla. Tesla, Model 3, Supercharger
and related names are trademarks of Tesla, Inc.
