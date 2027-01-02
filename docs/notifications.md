# Notifications

Choose which notifications are sent in Settings. Arrivals and departures are switched
on per place. All of them are posted to one address, `ALERT_URL`, as JSON:

```json
{"title": "Tesla Dash", "message": "The car has been unlocked for 10 minutes, away from home.", "body": "(the same text)", "topic": "(ALERT_TOPIC, when set)"}
```

The common receivers accept that body as it is:

| Receiver | `ALERT_URL` | Notes |
|---|---|---|
| ntfy | `https://ntfy.example.com/` | Set `ALERT_TOPIC`. Phone apps for iOS and Android |
| Apprise API | `http://apprise:8000/notify/<key>` | Forwards to Pushover, Telegram, Discord, Slack, email and many others |
| Home Assistant | `https://ha.example.com/api/webhook/<id>` | An automation with a webhook trigger; the text is `trigger.json.message` |
| n8n, Node-RED, anything else | Its webhook address | Reads `message` |

## On my way

Settings also has messages for other people, for example "when the car leaves Work
headed Home, tell Sam". Each message has its own address, in the same form as
`ALERT_URL`, so each person can have their own ntfy topic or Apprise key. It is sent
once, at the start of the drive, with the car's expected arrival time. If `PUBLIC_URL`
is set, the message can include a link that shows the drive so far and works until an
hour after the car is due.

## Home Assistant

Set `HASS_DISCOVERY` and each car appears in Home Assistant as a device, through MQTT
discovery, with its battery, range, charging state, location, temperatures and locks
as entities. Home Assistant must use the same broker as tesla-dash, and the broker
user needs to write to `homeassistant/#`. Set `HASS_DISCOVERY_PREFIX` if Home
Assistant uses another discovery prefix.

[Back to the README](../README.md)
