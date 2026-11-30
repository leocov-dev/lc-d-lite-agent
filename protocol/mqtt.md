# MQTT v1

MQTT 3.1.1 over TLS (`mqtts://`, port 8883). Works the same with the embedded Aedes broker and with Mosquitto. Payloads are UTF-8 JSON. Readers ignore unknown fields. Schemas: [`schemas/mqtt/`](schemas/mqtt/), plus `heartbeat` and `events`, which share the REST schemas.

Images never travel over MQTT. `image/available` only points at an HTTPS URL.

## Connection

| Field | Value |
|---|---|
| URL | `mqtt.url` from the registration response |
| Client ID | Device UUID |
| Username | Device UUID |
| Password | Device token |
| Clean session | `false` (QoS 1 messages queue while briefly offline) |
| Keep-alive | 60 s |
| Last will | `kiosk/{uuid}/status`, `{"state":"offline"}`, QoS 1, retained |

After connecting: subscribe, publish `status` `online` (retained), then call `GET /devices/config` to catch up. Reconnect with exponential backoff (1 s → 5 min, with jitter). A broker outage never touches Wi-Fi config or starts the portal.

## Topics

Prefix: `kiosk/{uuid}` (`{uuid}` = device UUID, lowercase).

| Topic | Direction | QoS | Retained | Schema |
|---|---|---|---|---|
| `kiosk/{uuid}/commands` | server → device | 1 | no | [`command`](schemas/mqtt/command.schema.json) |
| `kiosk/{uuid}/image/available` | server → device | 1 | yes | [`image-available`](schemas/mqtt/image-available.schema.json) |
| `kiosk/{uuid}/metadata` | server → device | 1 | yes | [`metadata`](schemas/mqtt/metadata.schema.json) |
| `kiosk/{uuid}/status` | device → server | 1 | yes | [`status`](schemas/mqtt/status.schema.json) |
| `kiosk/{uuid}/heartbeat` | device → server | 0 | no | [`heartbeat`](schemas/rest/heartbeat.request.schema.json) |
| `kiosk/{uuid}/events` | device → server | 1 | no | [`event`](schemas/rest/event.request.schema.json) |

Retained server topics give a reconnecting device the latest state without replay.

## Access control

A device may only touch its own prefix:

- Subscribe: `kiosk/{uuid}/commands`, `kiosk/{uuid}/image/available`, `kiosk/{uuid}/metadata`.
- Publish: `kiosk/{uuid}/status`, `kiosk/{uuid}/heartbeat`, `kiosk/{uuid}/events`.
- No wildcards. Everything else is denied. A denied subscribe gets SUBACK failure (0x80); a denied publish closes the connection.

The server's own client publishes and subscribes to `kiosk/+/...`. Revoking a device token disconnects the session and rejects reconnects.

## Behaviour

- **Commands:** ignore if `expires_at` has passed or `command_id` was already handled. Unknown `type`: ack `rejected`. Ack with an `events` message of type `command_ack` (`accepted`, then `completed` or `failed`).
- **image/available:** ignore if `version` ≤ the displayed version. Otherwise download, verify size and SHA-256, decode, swap, then send `image_displayed`. On failure keep the current image and send the matching `image_*_failed` event.
- **metadata:** if `config_version` > applied, fetch `GET /devices/config`, apply, then send `config_applied`.
- **heartbeat:** every `config.heartbeat_interval_s` seconds.
