# Configuration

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
| `ALERT_URL` | no | Where notifications are posted. See [Notifications](notifications.md) |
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

## Controls and Tesla scopes

Each control is shown only when the Tesla login in use is allowed to do it:

| Granted scope | Controls shown |
|---|---|
| `vehicle_cmds` | Send to car, trip sending |
| `vehicle_cmds` with the command proxy | Climate and its schedules, seats, defrost, Sentry, locks, trunks, windows, media, car name, valet, guest and PIN modes, speed limit, HomeLink, remote start, software updates |
| `vehicle_charging_cmds` or `vehicle_cmds`, with the command proxy | Charge limit, current, schedules, start and stop |
| none, or no sender | A read-only site |

[Back to the README](../README.md)
