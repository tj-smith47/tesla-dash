# Configuration

The site and recorder (`tesla-dash`):

| Variable | Required | Meaning |
|---|---|---|
| `VIN` | yes | The car's VIN, which names its MQTT topics. Several cars: VINs separated by commas, the first being the one shown by default |
| `DATABASE_URL` | yes | Postgres connection string |
| `LISTEN` | no | The address to serve on. Default `:8080` |
| `DEMO` | no | `1` shows a made-up car, without `VIN`, a broker or a sender. See [Installing](install.md#try-it-without-a-car) |
| `MQTT_URL`, `MQTT_USER`, `MQTT_PASSWORD` | yes | The broker fleet-telemetry publishes to |
| `TILES_DIR` | yes | Where downloaded map tiles are kept |
| `TILES_SOURCE` | no | Where tiles are downloaded from. Default: Protomaps daily builds |
| `TILES_COVER` | no | `west,south,east,north` to hold at street level from the start. Elsewhere the map follows the car |
| `GEOCODER_URL` | no | A Photon server |
| `ROUTER_URL` | no | An OSRM server |
| `SENDER_URL` | no | The sender, to enable sending and controls |
| `ALERT_URL` | no | Where notifications are posted. See [Notifications](notifications.md) |
| `ALERT_TOPIC` | no | The ntfy topic, when `ALERT_URL` is an ntfy server |
| `PUBLIC_URL` | no | The site's own address, for links in on-my-way messages |
| `PASSWORD` | no | Makes the site ask for this password. Unset, the site has no login and must sit behind your own |
| `HASS_DISCOVERY` | no | Any value makes each car appear in Home Assistant through MQTT discovery. The broker user needs to write to `homeassistant/#`, and Home Assistant must use the same broker |
| `HASS_DISCOVERY_PREFIX` | no | The discovery prefix, when Home Assistant is not using `homeassistant` |
| `PLUG_REMINDER_HOUR` | no | The hour, 0 to 23, after which a car at home and unplugged triggers a notification. Default `21` |
| `TZ` | no | The car's time zone, such as `Europe/Berlin`, for that hour, daily figures and the times in a TeslaFi import. Default: UTC. The Compose example requires it. One zone covers every car; see [Limits](limits.md) |
| `CAR_MODEL`, `CAR_COLOR` | no | Override the model label and the `#rrggbb` the car is drawn in. Default: read from the car |
| `CAR_YEAR` | no | How the model year, read from the VIN, is shown before the model: `short` for '26 (the default), `full` for 2026, `off` for none. Not added to a model given in `CAR_MODEL` |
| `THEME` | no | The default theme, a Tesla paint: `deep-blue`, `marine-blue`, `glacier-blue`, `ultra-red`, `red-multi-coat`, `midnight-cherry-red`, `solid-black`, `diamond-black`, `midnight-silver`, `stealth-grey`, `quicksilver`, `lunar-silver`, `stainless-steel` or `pearl-white`. Unset, it is the paint nearest the car's own. Each device can pick its own in Settings |
| `THEME_ACCENT` | no | A `#rrggbb` that replaces the theme's accent color |

The sender (`tesla-dash sender`):

| Variable | Required | Meaning |
|---|---|---|
| `VIN` | yes | The same VIN, or list of VINs, as the site |
| `TESLA_CLIENT_ID` | yes | Your Fleet API app's client id |
| `TESLA_REFRESH_TOKEN` | yes | From one sign-in; see [Commands](install.md#commands). Renewed and kept in `STATE_DIR` from then on |
| `STATE_DIR` | yes | A directory that survives restarts. Holds the renewed login and the request counts |
| `LISTEN` | no | The address to serve on. Default `:8081` |
| `TESLA_API` | no | Fleet API address for your region, from the table below. Default: North America and Asia-Pacific |
| `TESLA_TOKEN_URL` | no | Default: Tesla's token endpoint |
| `COMMAND_API`, `COMMAND_CA` | no | Tesla's vehicle-command proxy and its certificate. Without them only navigation can be sent |

| Region | `TESLA_API` |
|---|---|
| North America, Asia-Pacific except China | `https://fleet-api.prd.na.vn.cloud.tesla.com` |
| Europe, Middle East, Africa | `https://fleet-api.prd.eu.vn.cloud.tesla.com` |
| China, with an account on tesla.cn | `https://fleet-api.prd.cn.vn.cloud.tesla.cn` |

Tesla keeps this list under
[Regions and countries](https://developer.tesla.com/docs/fleet-api/getting-started/regions-countries).

The businesses loader (`places/`):

| Variable | Required | Meaning |
|---|---|---|
| `DATABASE_URL` | yes | The same database |
| `PLACES_BOXES` | yes | Areas to load as `west,south,east,north`, separated by `;`. Boxes must not overlap |
| `PLACES_MIN_CONFIDENCE` | no | Overture's confidence below which a place is left out. Default `0.5` |

The language, units, currency, price of a kWh, theme and notifications are set on the
site itself, under the settings button. A new installation shows these as setup pages
on the first visit.

## Controls and Tesla scopes

Each control is shown only when the Tesla login in use is allowed to do it:

| Granted scope | Controls shown |
|---|---|
| `vehicle_cmds` | Send to car, trip sending |
| `vehicle_cmds` with the command proxy | Climate and its schedules, seats, defrost, Sentry, locks, trunks, windows, media, car name, valet, guest and PIN modes, speed limit, HomeLink, remote start, software updates |
| `vehicle_charging_cmds` or `vehicle_cmds`, with the command proxy | Charge limit, current, schedules, start and stop |
| none, or no sender | A read-only site |

## Destinations the car replaces

A Tesla can pick a destination of its own when somebody gets in, which replaces one you
sent earlier. tesla-dash remembers the last destination sent to each car and sends it
again when the car reports another one, or none. This is on by default. Turn it off for
all cars under Settings, "Sent destinations", or with:

```bash
curl -X PUT localhost:8080/api/settings -d '{"holdDestination":false}'
```

The site cannot tell a destination the car picked from one the driver picked on the
car's screen. While it is on, a destination chosen in the car is replaced by the sent one
in these cases:

- the car is parked, or
- the car is less than 800 m from where it was when the destination was sent, or
- it is not known where the car was, and the drive began less than 3 minutes ago.

It stops for that destination, and the car keeps its own, when one of these happens:

| Limit | Value |
|---|---|
| The car gets close to the sent destination | 300 m |
| The destination was sent too long ago | 12 hours |
| It has been sent again too often | 10 times |
| The destination changes farther into the drive than the cases above | 800 m, or 3 minutes |

After each sending the site waits 20 seconds before it looks at what the car reports. The
values are constants in [`hold.go`](../hold.go).

## Tesla usage

Tesla bills Fleet API use per request and per streamed signal. `GET /api/usage`
estimates the current month, in UTC, for the whole account:

| Line | Counted | Per US dollar |
|---|---|---|
| `signals` | Readings stored from MQTT, for all cars | 150,000 |
| `commands` | Commands the sender made, including through the command proxy | 1,000 |
| `data` | Every other request the sender made | 500 |
| `wakes` | Requests to wake a car | 50 |

Tesla takes 10 dollars off each month. A request is counted when Tesla bills its answer:
any status below 500 except 301, 302, 401, 403, 404 and 429. The 408 a sleeping car
gives is billed. The sender keeps its counts for this month and the last in `STATE_DIR`
and serves them at `GET /usage`. Without a sender only the signals are listed.

This is an estimate. It leaves out other apps on the same Tesla account, signals that
never reached tesla-dash, and anything from before `since`, when counting began. The bill
in your Tesla developer account is the one that counts. Prices are Tesla's and may
change: see [Billing and limits](https://developer.tesla.com/docs/fleet-api/billing-and-limits).

[Back to the README](../README.md)
