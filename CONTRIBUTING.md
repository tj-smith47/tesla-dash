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
4. Run `task test` and `task lint`.
5. Commit with [conventional commit](https://www.conventionalcommits.org/) messages.
6. Push and open a PR against `master`.

## Development Setup

You need Go (the version in `go.mod`), [Task](https://taskfile.dev), Node.js for the
page's syntax check, and `golangci-lint`.

```bash
task test    # go vet, go test, and a syntax check of the page's modules
task lint    # golangci-lint
task build
```

To run it you need Postgres and an MQTT broker; `deploy/compose/` starts both. You can
work on the page without a car by publishing readings to the broker yourself:

```bash
mosquitto_pub -t telemetry/<VIN>/v/BatteryLevel -m 61
mosquitto_pub -t telemetry/<VIN>/v/Location -m '{"latitude":47.6,"longitude":-122.33}'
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

## Releases

Every push to `master` is tagged and released by the `AutoTag` and `release`
workflows. The commit message picks the version:

| In the message | Result |
|---|---|
| nothing | patch, `1.0.0` to `1.0.1` |
| `#minor` | `1.0.0` to `1.1.0` |
| `#major` | `1.0.0` to `2.0.0` |
| `#none` | no tag and no release |
