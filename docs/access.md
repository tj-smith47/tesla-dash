# Access and privacy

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

Behind any reverse proxy or tunnel, check two of its limits:

- **Size of a request.** Restoring a backup sends the whole file in one request, up to
  4 GB. Many proxies refuse that, some from 1 MB on.
- **Waiting time.** A command waits for the car to wake up and can take 75 seconds.

In nginx, for example:

```nginx
client_max_body_size 4g;
proxy_read_timeout 90s;
```

A hosted tunnel can have limits you cannot change. Restore the backup from a machine that
reaches the site directly in that case.

The site only accepts changes from its own origin, so a page on another site cannot
send commands through a signed-in browser.

What leaves your network:

| To | What | Why |
|---|---|---|
| Tesla | Destinations and commands you send | They are relayed to the car |
| Tesla | Requests for what the car does not stream: its state and options, recent alerts, release notes, service status, drivers, schedules, chargers nearby, charging history and invoices, and the account's details | Shown on the site. Only with the sender |
| Your notification receiver: `ALERT_URL`, and the addresses of on-my-way messages | The text of each message. It can hold the car's name, the names of your places, an arrival time and a link that shows the drive | You chose to be told. A receiver run by somebody else can read them |
| Home Assistant, through your broker | The car's readings, its position included | Only with `HASS_DISCOVERY` |
| Protomaps | Requests for map tile ranges | Tiles for areas the car visits are downloaded once and kept |
| Geofabrik, Overture, Photon's index host | Downloads of whole regions | The data is then searched locally |

Searches, address lookups and routes are answered on your own machines.

[Back to the README](../README.md)
