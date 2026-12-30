<div align="center">

# tesla-dash

A self-hosted dashboard for your Tesla: every drive and charge on your own map,
and the controls you use every day.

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

tesla-dash reads the car's own telemetry stream, keeps the history in your database,
and draws it on a map. Map tiles, addresses, routes and business listings are served
from your own machines, so the car's position is not sent anywhere to be looked up.
The site takes its name, model and paint color from the car, and one site can hold
several cars.

## Features

Everything here is in one place, in any browser, in English, Simplified Chinese,
German, French or Dutch.

### What the Tesla app does not do

**Drives and places**

- Every drive on the map, with playback, speed and battery graphs, and the share
  driven by Full Self-Driving.
- Drives grouped into home-to-home trips, with totals by day, week, month or any range.
- Any place named, with every visit to it listed.
- A link to chosen past drives that works for seven days without a login.
- Any drive exported as GPX.

**Charging and battery**

- Every charging session with its energy, power, place and cost. Supercharger sessions
  show what Tesla billed, with the PDF receipt; the rest are estimated at your price.
- The charging curve of every session: power against battery level.
- Battery health: the range and energy a full pack holds, day by day.
- Percent lost per day while parked.
- Energy per mile by outside temperature and by speed.

**The car**

- Battery pack and motor temperatures, and lifetime energy used.
- The car's recent alerts with Tesla's advice.
- Every time Sentry noticed something or the alarm went off, and where.
- Every software version the car has run, with dates.
- Hours spent driving, charging, awake and asleep each week.

**Planning**

- Multi-stop trips saved for reuse, with charging stops added when a leg is longer
  than the range. Each stop is sent when the car parks at the one before.
- A departure time on a trip: the cabin starts 30 minutes ahead and the first stop is
  on the screen.
- If the car replaces your destination as you get in, it is sent once more.

**Notifications**

- Your choice of notifications, sent to your own webhook: alarm, left unlocked away
  from home, not plugged in at home by evening, update ready, low tire, and arrivals
  and departures per place.
- "On my way": a message to someone when a drive starts from one place or toward
  another, with the arrival time and a live link.

**Your data**

- The history lives in your database, with one backup file that restores into a new
  installation.
- Import from a TeslaFi export or TeslaMate's positions table.
- Each car appears in Home Assistant as a device.

### What you already use the app for

- Climate, seats, defrost and climate schedules
- Locks, trunks, windows, lights, horn and Sentry
- Charge limit, charging current, charging schedules, start and stop
- Media, car name, valet and guest mode, PIN to drive, speed limit
- Software update install, and sending a destination

Each control appears only when your Tesla login is allowed to use it. With no
commands granted, the site is read-only.

<p align="center">
  <img src="docs/images/car.png" alt="The Car tab: climate, locks, Sentry and the car's readings" width="24%">
  <img src="docs/images/charging.png" alt="The Charging tab: charge limit, current, and a session's charging curve" width="24%">
  <img src="docs/images/insights.png" alt="The Insights tab: battery health, energy use and time use" width="24%">
  <img src="docs/images/totals.png" alt="The Totals tab: distance, energy, cost and most visited places" width="24%">
</p>

## Quick start

You need a Tesla developer account with a Fleet API app, and
[Tesla fleet-telemetry](https://github.com/teslamotors/fleet-telemetry) reachable
by the car. [Installing](docs/install.md) has the full list.

```bash
cd deploy/compose
cp .env.example .env        # VIN, a database password, your time zone
docker compose up -d        # the site is on 127.0.0.1:8080
docker compose --profile controls up -d   # with commands
```

Do not put the site on the internet without a login. See
[Access and privacy](docs/access.md).

## Documentation

| Page | What it covers |
|---|---|
| [Installing](docs/install.md) | How the parts fit together, what you need, Docker Compose and Kubernetes |
| [Configuration](docs/configuration.md) | Every environment variable, and which Tesla scopes enable which controls |
| [Access and privacy](docs/access.md) | Logins, share links, and what leaves your network |
| [Notifications](docs/notifications.md) | Receivers, on-my-way messages and Home Assistant |
| [Languages and themes](docs/customizing.md) | Adding a language, themes and car drawings |
| [Limits](docs/limits.md) | What Tesla does not offer and what is approximate |

## Development

```bash
task test    # go vet, go test, and a syntax check of the page's modules
task lint    # golangci-lint
task build
```

The page is plain HTML, CSS and JavaScript modules in `web/`, embedded in the binary.
It has no build step.

See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

MIT. See `LICENSE`, and `THIRD_PARTY.md` for the bundled libraries and the map data.

This project is not affiliated with or endorsed by Tesla. Tesla, Model 3, Supercharger
and related names are trademarks of Tesla, Inc.
