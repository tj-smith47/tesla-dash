<div align="center">

# tesla-dash

A self-hosted dashboard for your Tesla.

[![test](https://github.com/tj-smith47/tesla-dash/actions/workflows/test.yml/badge.svg)](https://github.com/tj-smith47/tesla-dash/actions/workflows/test.yml)
[![release](https://github.com/tj-smith47/tesla-dash/actions/workflows/release.yml/badge.svg)](https://github.com/tj-smith47/tesla-dash/actions/workflows/release.yml)
[![Version](https://img.shields.io/github/v/release/tj-smith47/tesla-dash)](https://github.com/tj-smith47/tesla-dash/releases/latest)
[![Go Reference](https://pkg.go.dev/badge/github.com/tj-smith47/tesla-dash.svg)](https://pkg.go.dev/github.com/tj-smith47/tesla-dash)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

[Features](#features) •
[Quick start](#quick-start) •
[Documentation](#documentation) •
[Development](#development)

</div>

![The Activity tab: a week of drives drawn on the map, with the trip list beside it](docs/images/activity.png)

tesla-dash records your car's telemetry into Postgres and shows it on a map. Map
tiles, address search, routing and business listings run on your own hardware.

## Features

### Drives

- Record your drive history and play it back on the map
- Speed and battery graphs for each drive
- See how much of a drive was on Full Self-Driving
- Group drives into home-to-home trips
- Label a drive, and see totals by label
- See who drove each drive, and totals by driver
- Totals by day, week, month or custom range
- Name a place and track visits to it
- Share past drives with a link that expires after seven days
- Export drives as GPX

![A drive selected on the map, with its playback bar, stats and speed and battery graphs](docs/images/drive.png)

### Labels and drivers

Select a drive to give it a label, such as "Work". To record who drove, name the
drivers under Settings; the first is the default. With two or more names, each drive
shows its driver and you can change it there. With several cars, the names are shared and
each car can have its own default. A new default also applies to past drives whose driver
was never changed by hand. Share links show neither. The CSV export and the drive search
include both.

```bash
curl -X POST localhost:8080/api/labels -d '{"start":"2026-12-29T08:00:00Z","label":"Work"}'
curl -X PUT  localhost:8080/api/driver-names -d '{"drivers":["Alex","Robin"]}'
curl -X POST localhost:8080/api/driver -d '{"start":"2026-12-29T08:00:00Z","driver":"Robin"}'
```

`start` is the drive's start as `GET /api/drives` gives it. An empty `label` or
`driver` removes it. If the site has a login, these requests need it too.

### Charging

- Charging history with energy, power, location and cost
- Billed amounts and PDF receipts for Supercharger sessions
- Charging curves
- Battery health over time
- Parked drain per day
- Energy use by temperature and by speed

### Car

- Battery pack and motor temperatures, lifetime energy used
- Recent alerts
- Sentry and alarm events
- Software version history
- Time spent driving, charging, awake and asleep

### Trip planning

- Plan multi-stop trips and save them for reuse
- Add stops by search, from your saved places or by clicking the map, and drag to reorder
- Route and stops drawn on the map, with drive time and arrival battery per leg
- Charging stops added when a leg is longer than the range
- Schedule a departure to precondition the cabin and send the first stop
- [Re-sends your destination](docs/configuration.md#destinations-the-car-replaces) if the
  car replaces it

![The Plan tab: a three-stop trip with drive times and arrival battery, and the route on the map](docs/images/plan.png)

### Notifications

- Alarm, left unlocked, not plugged in at home, update ready, low tire
- Arrivals and departures per place
- "On my way" messages to someone else, with ETA and a live link
- Works with ntfy, Apprise, Home Assistant or any webhook

### Controls

- Climate, seats, defrost and climate schedules
- Locks, trunks, windows, lights, horn and Sentry
- Charge limit, charging current, charging schedules, start and stop
- Media, car name, valet and guest mode, PIN to drive, speed limit
- Install software updates
- Send a destination to the car

Controls follow the scopes on your Tesla token. Without command scopes the site
is read-only.

### General

- Multi-car support
- Estimate of this month's Tesla API bill
- Demo mode with made-up drives, to try it without a car
- `tesla-dash check` to find what is missing in a new setup
- Home Assistant integration through MQTT discovery
- Backup and restore
- Import from TeslaFi and TeslaMate
- Optional built-in password login
- Themes in Tesla's paint colors, plus your own
- Available in English, Simplified Chinese, German, French and Dutch

<p align="center">
  <img src="docs/images/car.png" alt="The Car tab: climate, locks, Sentry and the car's readings" width="24%">
  <img src="docs/images/charging.png" alt="The Charging tab: charge limit, current, and a session's charging curve" width="24%">
  <img src="docs/images/insights.png" alt="The Insights tab: battery health, energy use and time use" width="24%">
  <img src="docs/images/totals.png" alt="The Totals tab: distance, energy, cost and most visited places" width="24%">
</p>

## Quick start

Requires a Tesla developer account with a Fleet API app, and
[fleet-telemetry](https://github.com/teslamotors/fleet-telemetry) set up for your
car. See [Installing](docs/install.md) for the details.

```bash
cd deploy/compose
cp .env.example .env        # VIN, a database password, your time zone
docker compose up -d        # the site is on 127.0.0.1:8080
docker compose --profile controls up -d   # with commands
```

Don't expose the site to the internet without a login. See
[Access and privacy](docs/access.md).

## Documentation

- [Installing](docs/install.md): requirements, Docker Compose, Kubernetes
- [Configuration](docs/configuration.md): environment variables and Tesla scopes
- [Access and privacy](docs/access.md): logins, share links, what leaves your network
- [Notifications](docs/notifications.md): receivers, on-my-way messages, Home Assistant
- [Languages and themes](docs/customizing.md): adding a language or a theme
- [Limits](docs/limits.md): what Tesla doesn't offer and what is approximate

## Development

```bash
task test    # go vet, go test, and a syntax check of the page's modules
task lint    # golangci-lint
task build
```

The frontend is plain HTML, CSS and JavaScript modules in `web/`, embedded in the
binary. There is no build step.

See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

MIT. See `LICENSE`, and `THIRD_PARTY.md` for the bundled libraries and the map data.

This project is not affiliated with or endorsed by Tesla. Tesla, Model 3, Supercharger
and related names are trademarks of Tesla, Inc.
