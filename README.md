# tesla-dash

A self-hosted site for one Tesla: where it is, where it has been, how it charged, and a
few controls. It reads the car's own telemetry stream, keeps the history in your
database, and draws it on a map whose tiles, addresses, routes and business listings
all come from your own servers. A position is never sent to a third party to be
looked up.

The site takes its title from the name you gave the car, and shows the car's model and
paint color as the car reports them.

## What it does

| Area | What you get |
|---|---|
| Map | Live position, the current trip with its destination, past drives you can replay |
| Activity | Drives grouped into home-to-home trips, stops named by address, business or your own labels |
| Places | Save and name places, see every visit to one, arrival and departure alerts |
| Search | Addresses, towns and businesses, nearest and in-view first; long-press the map to drop a pin |
| Sending | Send a place to the car's navigation; plan a multi-stop trip that feeds the car one stop at a time |
| Trip planning | Drive times, battery on arrival, charging stops added when the trip is longer than the range, a departure time that warms the cabin 30 minutes ahead |
| Charging | Sessions with energy and power, charge limit and current, start and stop |
| Car | Battery, range, tires, climate, seats, defrost, sentry, software updates |
| Overlays | Chargers and nearby businesses, each switched on or off |
| Sharing | A link that shows a chosen range of drives for seven days, without a login |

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
  tesla-dash reads, to use in your telemetry configuration.
- Postgres 13 or newer. tesla-dash creates its own tables.
- For sending and controls: the scopes `vehicle_cmds` and `vehicle_charging_cmds` on top
  of `vehicle_device_data` and `vehicle_location`, and the car paired with your app's
  virtual key.
- Somewhere to run containers. The examples are for Kubernetes.

## Settings

The site and recorder (`tesla-dash`):

| Variable | Required | Meaning |
|---|---|---|
| `VIN` | yes | The car's VIN, which names its MQTT topics |
| `DATABASE_URL` | yes | Postgres connection string |
| `MQTT_URL`, `MQTT_USER`, `MQTT_PASSWORD` | yes | The broker fleet-telemetry publishes to |
| `TILES_DIR` | yes | Where downloaded map tiles are kept |
| `TILES_SOURCE` | no | Where tiles are downloaded from. Default: Protomaps daily builds |
| `TILES_COVER` | no | `west,south,east,north` to hold at street level from the start. Elsewhere the map follows the car |
| `GEOCODER_URL` | no | A Photon server |
| `ROUTER_URL` | no | An OSRM server |
| `SENDER_URL` | no | The sender, to enable sending and controls |
| `ALERT_URL` | no | A webhook that receives alerts as `{"message": "..."}` |
| `CAR_MODEL`, `CAR_COLOR` | no | Override the model label and the `#rrggbb` the car is drawn in. Default: read from the car |
| `THEME` | no | The default theme: `midnight`, `graphite`, `ember`, `forest` or `daylight`. Each device can pick its own from the layers button |
| `THEME_ACCENT` | no | A `#rrggbb` that replaces the theme's accent color |

The sender (`tesla-dash sender`):

| Variable | Required | Meaning |
|---|---|---|
| `VIN` | yes | The car's VIN |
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

## Themes and car drawings

Five presets ship, and the map is recolored to match whichever is in use. A preset is
ten colors in the `THEMES` table at the top of `web/app.js`; add an entry there to make
your own.

```js
ember: { name: "Ember", bg: "#120b09", panel: "#1b110e", row: "#2a1a15", line: "#43291f",
         text: "#f7ebe4", dim: "#bd9d8d", accent: "#ff7a45", live: "#ffd166", ink: "#1a0a04", warn: "#ffd166" },
```

The car is drawn in its own shape for Model S, 3, X, Y and Cybertruck, chosen from the
model the car reports, in the paint color it reports. The shapes are the `CARS` table in
the same file.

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

**tesla-dash has no login of its own.** Anyone who can reach it can see where the car is
and, with the sender configured, send it destinations, change its charging, run its
climate and switch Sentry mode. Put it behind your own authentication (a reverse
proxy with single sign-on, a VPN, or a private network) and do not expose it bare.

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

- One car per installation.
- US units only: miles, °F and psi.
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
