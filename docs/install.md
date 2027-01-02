# Installing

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

## Try it without a car

`demo.yaml` runs the site and Postgres with five weeks of made-up drives and charges
around Seattle. It needs no Tesla account, broker or sender, and has no controls.

```bash
cd deploy/compose
docker compose -f demo.yaml up -d      # http://127.0.0.1:8080
docker compose -f demo.yaml down -v    # stop it and delete its data
```

The first start downloads map tiles for the area, so the map fills in over a few
minutes. The drives are dated back from the first start; `down -v` and `up` makes them
recent again. Outside Compose, set `DEMO=1` and give it an empty database of its own.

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

## Docker Compose

`deploy/compose/` runs the site, Postgres, the MQTT broker and Tesla's telemetry
server. The sender and command proxy are in a separate profile, `controls`. Images are
published to `ghcr.io/tj-smith47/tesla-dash` on each release.

```bash
cd deploy/compose
cp .env.example .env        # fill in VIN, DB_PASSWORD and TZ, the car's time zone
docker compose up -d        # the site is on 127.0.0.1:8080
docker compose --profile controls up -d   # with commands, see below
```

The variables in [Configuration](configuration.md) go in `.env`.

The telemetry server needs the certificate for the public name your car connects to,
as `certs/tls.crt` and `certs/tls.key`; Tesla's fleet-telemetry guide covers issuing it
and pointing the car at it. Photon and OSRM are optional. Give their addresses in `.env` if you
run them.

## Commands

Sending a destination or a command needs a key the car has accepted, a certificate
between the sender and Tesla's command proxy, and one sign-in with your Tesla account.

**1. The key pair.** Commands are signed with the private half.

```bash
mkdir -p signing && cd signing
openssl ecparam -name prime256v1 -genkey -noout -out private-key.pem
openssl ec -in private-key.pem -pubout -out public-key.pem
```

Keep `private-key.pem` secret. Serve `public-key.pem` at
`https://<your domain>/.well-known/appspecific/com.tesla.3p.public-key.pem`, where the
domain is the one you gave your Fleet API app, and
[register the domain](https://developer.tesla.com/docs/fleet-api/endpoints/partner-endpoints)
with Tesla. If you did this for fleet-telemetry already, use that key pair.

**2. The proxy's certificate.** The sender reaches the proxy as `signer` in Compose and
as `localhost` in Kubernetes. This certificate names both:

```bash
openssl req -x509 -nodes -newkey ec \
  -pkeyopt ec_paramgen_curve:secp384r1 -pkeyopt ec_param_enc:named_curve \
  -subj '/CN=signer' -addext 'subjectAltName = DNS:signer, DNS:localhost' \
  -addext 'extendedKeyUsage = serverAuth' \
  -addext 'keyUsage = digitalSignature, keyCertSign, keyAgreement' \
  -keyout tls-key.pem -out tls-cert.pem -sha256 -days 3650
```

In Compose, keep the files in `deploy/compose/signing`, or set `SIGNING_DIR`. The proxy
runs as user 65532 and stops with "permission denied" unless that user can read both
private keys: `sudo chown 65532 private-key.pem tls-key.pem`. In Kubernetes, paste the
three files into the `tesla-dash-sender-signing` secret.

**3. The sign-in.** Follow Tesla's page on
[third-party tokens](https://developer.tesla.com/docs/fleet-api/authentication/third-party-tokens)
once, with the Tesla account that has the car. Ask for these scopes:

```
openid offline_access vehicle_device_data vehicle_location vehicle_cmds vehicle_charging_cmds
```

`audience` in the second request is the `TESLA_API` address of
[your region](configuration.md). Put the `refresh_token` of the answer in
`TESLA_REFRESH_TOKEN`. Each refresh token works once and expires after three months. The
sender renews it and keeps the newest in `STATE_DIR`, so do not use the same one in
another program.

**4. The pairing.** On the phone with the Tesla app, open
`https://tesla.com/_ak/<your domain>` and approve the key for the car.

**5. The sender.** In Compose, set `SENDER_URL=http://sender:8081` in `.env` and start the
`controls` profile. `tesla-dash check` then shows what the login allows.

Tesla's pages on [the app and its key](https://developer.tesla.com/docs/fleet-api/getting-started/what-is-fleet-api),
[pairing](https://developer.tesla.com/docs/fleet-api/virtual-keys/developer-guide) and the
[command proxy](https://github.com/teslamotors/vehicle-command) have the details.

## Checking your setup

`tesla-dash check` reads the same environment as the site, tests each part and exits
with 1 if any of them failed. It changes nothing.

```console
$ docker compose exec site /tesla-dash check
ok    environment      required variables are set
ok    database         connected, schema present
FAIL  telemetry        nothing received from VIN ending 0001 yet: is the car paired and its telemetry configured?
ok    mqtt             connected to tcp://broker:1883
ok    sender           reachable; commands, charging and navigation allowed
skip  geocoder         GEOCODER_URL not set: stops show as coordinates
ok    router           reachable
ok    tiles            /tiles is writable
skip  public link      PUBLIC_URL not set: on-my-way messages carry no link
skip  notifications    ALERT_URL not set: none are sent
```

On Kubernetes: `kubectl -n tesla-dash exec deploy/tesla-dash -- /tesla-dash check`.
`skip` marks an optional part that is not set up, and what goes without it. A car that
has been offline for a day also fails the telemetry check.

## Kubernetes

`deploy/kubernetes/` is a working example to adapt: the site, the sender, Photon, OSRM
and the monthly businesses load, each with a network policy.

It expects these to exist already, and does not include them:

| What | Where |
|---|---|
| Postgres, on port 5432 | Namespace `tesla-dash`, pods labeled `app: postgres` |
| An MQTT broker, on port 1883 | Namespace `tesla-dash`, pods labeled `app: mqtt` |
| Tesla's fleet-telemetry, publishing to that broker | Anywhere |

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

# 5. Give the router its roads, once. Regions are paths on download.geofabrik.de,
#    such as europe/denmark. Needs docker; these two took about 9 GB of memory.
deploy/router-data.sh north-america/us/washington north-america/us/oregon

# 6. Load businesses now instead of waiting for the monthly run.
kubectl -n tesla-dash create job --from=cronjob/tesla-dash-places tesla-dash-places-now
```

Things to change for your cluster:

- `TZ` in `deployment.yaml` is the car's time zone. The example has UTC.
- `TESLA_API` in `sender.yaml` is for North America and Asia-Pacific.
  [Configuration](configuration.md) lists the other regions.
- `networkpolicy.yaml` finds Postgres and the broker by the labels above, in the site's own
  namespace. If yours are elsewhere, add a `namespaceSelector` or an address to those rules.
- The same file lets the site reach one private address for notifications. It is a
  placeholder, `192.0.2.10:8123`: put in the address and port of your own receiver, such as
  ntfy, Apprise or Home Assistant. One on the public internet over HTTPS needs no rule.
- The volume and memory in `router.yaml` fit two US states. A larger region needs more.
- `PLACES_BOXES` in `places.yaml` and `TILES_COVER` in `deployment.yaml` hold example areas.
- Photon downloads a North America index (about 16 GB) on first start. Set `INDEX_URL`
  for another region.
- There is no Ingress in the example. See [Access and privacy](access.md) before adding one.

[Back to the README](../README.md)
