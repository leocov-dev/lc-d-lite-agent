# REST API v1

Base: `https://<server>/api/v1`. HTTPS only, certificate verified. Bodies are JSON (`Content-Type: application/json`). Schemas: [`schemas/rest/`](schemas/rest/). Errors use [`error.schema.json`](schemas/rest/error.schema.json) on every 4xx/5xx. Readers ignore unknown fields.

## Auth

| Endpoint | Auth |
|---|---|
| `POST /devices/register` | Pairing code in body. No token |
| Everything else | `Authorization: Bearer <device_token>` |

The device token is opaque, issued at registration, and individually revocable. The server stores only its hash. A revoked or unknown token returns `401` with `unauthorized` or `device_revoked`. On `device_revoked` the device stops retrying and shows a "needs re-commissioning" screen. It does **not** erase Wi-Fi or start the portal on its own.

## Endpoints

### `POST /devices/register`

Request [`register.request`](schemas/rest/register.request.schema.json) → `201` [`register.response`](schemas/rest/register.response.schema.json).

- Sent by the portal after Wi-Fi validates and the server answers over HTTPS.
- Pairing code: 8 Crockford base32 characters (`0-9`, `A-Z` without `I L O U`), shown as `ABCD-1234`. Case-insensitive, hyphen optional. Single-use, expires 15–30 min after issue, bound to an account or group.
- Rate limit: per source IP and per device UUID. Exceeding it returns `429 rate_limited` with `retry_after_s`.
- Same UUID with a new valid code: re-registration. The server issues a new token and revokes the old one.
- The device is commissioned only after a `201`. It writes the token and config atomically to the config partition.

| Status | `error.code` | Portal shows |
|---|---|---|
| 400 | `validation_failed` | Field problem |
| 403 | `pairing_code_invalid` | "Code not recognised" |
| 410 | `pairing_code_expired` | "Code expired, get a new one" |
| 409 | `pairing_code_used` | "Code already used" |
| 429 | `rate_limited` | "Too many attempts, wait N s" |

### `GET /devices/config`

→ `200` [`config.response`](schemas/rest/config.response.schema.json): desired config, latest assigned image (if any), and `server_time`. Called after boot, after reconnect, and when `metadata.config_version` is newer than the applied one.

### `POST /devices/heartbeat`

Body [`heartbeat.request`](schemas/rest/heartbeat.request.schema.json) → `204`. Fallback only; the normal path is the MQTT `heartbeat` topic.

### `POST /devices/events`

Body [`event.request`](schemas/rest/event.request.schema.json) → `202`. Fallback when MQTT is down. `event_id` is chosen by the device so retries de-duplicate.

### `GET /images/{image_id}`

→ `200 image/png`. The URL comes from `image/available` or `config.image`. The device streams into RAM, rejects anything larger than `size_bytes`, then checks SHA-256 before decoding.

## Time

Responses that carry `server_time` let the device notice a wrong clock. A TLS failure such as "certificate not yet valid" is a clock problem, not an auth problem: wait for NTP (or use the `Date` header fallback from Spike 7) and retry. Never drop credentials because of it.

## Logging

Never log pairing codes, device tokens, or Wi-Fi passwords, on either side.
