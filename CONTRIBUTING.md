# Contributing to tesla-dash

Thank you for your interest in contributing.

## Code of Conduct

Please read and follow the [Code of Conduct](CODE_OF_CONDUCT.md).

## How to Contribute

### Reporting Bugs

1. Search [existing issues](https://github.com/tj-smith47/tesla-dash/issues) first.
2. Include the image tag or commit you run, and how you run it.
3. Include the site's log lines and any browser console errors.
4. Remove VINs, tokens and home addresses from anything you paste.

### Suggesting Features

Open a [feature request](https://github.com/tj-smith47/tesla-dash/issues/new?template=feature_request.yml)
with the problem, your proposed solution and any alternatives.

### Translations

Each language is one file in `web/lang/`. [Languages and themes](docs/customizing.md) explains how to
add one or correct an existing one. `task test` reports missing keys.

### Pull Requests

1. Fork the repository.
2. Create a branch: `git checkout -b feat/my-feature`.
3. Make your changes following the standards below.
4. Run `task test`, `task test-db` and `task lint`.
5. Commit with [conventional commit](https://www.conventionalcommits.org/) messages.
6. Push and open a PR against `master`.

## Development Setup

You need Go (the version in `go.mod`), [Task](https://taskfile.dev), Node.js for the
page's syntax check, and `golangci-lint`.

```bash
task test    # go vet, go test, and a syntax check of the page's modules
task test-db # the tests that need Postgres too, on a throwaway one (needs Docker)
task lint    # golangci-lint
task build
task build-all # compile for Linux, macOS, Windows, FreeBSD and OpenBSD
```

Releases are container images for Linux. On Windows and the BSDs the site does not know
how much room is left on the tiles volume, so it downloads tiles without checking.

To run it you need Postgres and an MQTT broker; `deploy/compose/` starts both. You can
work on the page without a car by publishing readings to the broker yourself. Its port is
not published in Compose, so run the command inside its container:

```bash
cd deploy/compose
docker compose exec broker mosquitto_pub -t telemetry/<VIN>/v/BatteryLevel -m 61
docker compose exec broker mosquitto_pub -t telemetry/<VIN>/v/Location -m '{"latitude":47.6,"longitude":-122.33}'
```

## Standards

- **Go:** one package, standard library first, no new dependency for what a few lines
  can do. Handle every error or set it aside explicitly.
- **Page:** plain HTML, CSS and JavaScript modules in `web/`, no framework and no build
  step. Build controls from the components in `web/js/ui.js`.
- **Text:** every string a person reads goes through the catalogs in `web/lang/`, in
  every language.
- **Controls:** anything that sends a command carries the class that hides it when the
  login lacks the scope, and anything that opens or unlocks the car asks first.
- **Privacy:** nothing may send the car's position to a third party. No real VINs,
  tokens or home coordinates in code, tests or examples.
- **Comments:** explain why, not what.
- **Tests:** logic with a branch, a parser, or a money or security path gets a test.

## Page layout

The page follows a few rules, so a new control lands where the others like it are.

- A tab is made of parts under a heading, and a part holds its readings together
  with the controls that change them: the cabin temperature sits with the climate
  controls, the charge port with start and stop charging.
- What belongs to the whole tab is a button across from the tab's title
  (`tabAction` in `web/js/ui.js`): Recent alerts on Car, Save or load on Plan.
- One value and a Set button stay in the tab. Anything with more than one field,
  and anything that adds to or edits a list, opens in the shared dialog
  (`openSheet`): a schedule, the time to leave, saved trips, PIN settings.
- A list that is fetched from Tesla on demand is folded (`moreFrom`) and says
  when it has nothing.
- No new tabs.

## Data growth

The car sends a few thousand readings a day and nothing deletes them, so the `readings`
table reaches millions of rows. The site runs in 256 MB of memory, so what a request
reads must not depend on how long the car has been recorded.

- **Every query on `readings` has a lower bound on `ts` or a `LIMIT`.** A test
  (`growth_test.go`) reads all SQL in the code and fails on one that has neither. The
  few exceptions are listed there with a reason.
- **The newest value of a field comes from `latest`** in `stats.go`, which looks up one
  row per field. `DISTINCT ON (field)` reads the whole history to find the same rows.
- **Finished drives and days are stored.** `summaries.go` keeps each finished drive in
  `drive_summaries` and each finished day's battery estimate in `health_days`. For a
  range that can be long, call `summaries`; it returns drives without their tracks.
  Names, addresses, labels and drivers are not stored. They are filled in for each request, so
  changing one never makes a stored drive wrong.
- **Raise `summaryFormat` when you change how drives or days are worked out**, or what
  is stored of them. Every site then builds its rows again at its next start. A test
  fails if the results change and the number does not.
- **Long ranges are streamed.** Over 32 days, `/api/drives` and share links send thinned
  tracks, one drive at a time. A GPX export has every point and is written a month at a
  time (`monthly`). There is no limit on the range a person can choose.
- **Lists on the page are drawn in parts** with `inParts` in `web/js/ui.js`, as the
  reader scrolls.

Readings that arrive late, and readings from a restored backup, make the site work out
the drives after them again. It cannot notice readings that you delete or change by
hand. After doing that, empty the stored rows with
`TRUNCATE summarized, drive_summaries, health_days`. They are built again at the next
request.

## Releases

Every push to `master` is tagged and released by the `AutoTag` and `release`
workflows. The message of the newest commit in the push picks the version; earlier
commits in the same push are not read:

| In the message | Result |
|---|---|
| nothing | patch, `1.0.0` to `1.0.1` |
| `#minor` | `1.0.0` to `1.1.0` |
| `#major` | `1.0.0` to `2.0.0` |
| `#none` | no tag and no release |

A push that changes only documentation or the workflows is not tagged. Release
notes are built from the subjects of `feat`, `fix` and `perf` commits, so write
each subject as a line a user of the site would read. A commit that carries several
changes can list each on its own `feat:`, `fix:` or `perf:` line in the body; every
such line becomes an entry.
