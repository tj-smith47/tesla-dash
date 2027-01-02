# Security Policy

## Supported Versions

The latest release is supported. Fixes are not backported.

## Reporting a Vulnerability

**Do not open a public issue for security vulnerabilities.**

Report it privately through GitHub:
[Report a vulnerability](https://github.com/tj-smith47/tesla-dash/security/advisories/new).
Include:

- A description of the problem
- Steps to reproduce it
- What an attacker could do with it
- A suggested fix, if you have one

### Response Timeline

- **48 hours**: acknowledgment of receipt
- **7 days**: initial assessment and severity rating
- **30 to 90 days**: resolution, depending on complexity

## What tesla-dash handles

- **A Tesla login.** The sender holds a refresh token that can unlock the car, send it
  destinations and change its charging. It runs apart from the site so the process
  serving the page holds no Tesla credentials. The newest token is in `STATE_DIR`, in
  plain text in a file only its user can read.
- **Notification addresses.** `ALERT_URL` and the addresses of on-my-way messages can be
  secrets in themselves, as a webhook's is. The messages can name the car and your places.
- **The car's location history**, in your Postgres database.
- **A command signing key**, held by Tesla's vehicle-command proxy next to the sender.

## Running it safely

- Do not put the site on the internet without a login. Set `PASSWORD`, or put it behind
  your own sign-in. See docs/access.md.
- Share links under `/s/` work without a login by design. Each shows a fixed range of
  past drives until it expires. Revoke links you no longer need.
- Keep the sender reachable only from the site. It has no login, and the site talks to it
  over plain HTTP in both examples. The Kubernetes example has a network policy for this;
  in Compose its port is not published. Put the two on a private network if they run on
  different machines.
- The log shows a car by the last four characters of its VIN, and a notification address
  by its server only. Errors can still hold other details, so read log lines before you
  post them.
- Give the site's MQTT user read access to the telemetry topics only, plus write access
  to the Home Assistant discovery prefix if you use it.
- Grant the Tesla app only the scopes you want. Controls the login is not allowed to use
  are hidden.
- A backup file holds every reading, place and setting. Treat it like the database.
