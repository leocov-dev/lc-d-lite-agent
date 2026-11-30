# Protocol (agent notes)

Human overview: [README.md](README.md). Project-wide rules: [../AGENTS.md](../AGENTS.md).

Scope: single source of truth for messages shared by agent, portal, and server.

## Layout
- `schemas/common.schema.json` – shared `$defs` (uuid, versions, sha256, capabilities, device_config, mqtt_connection).
- `schemas/rest/*.schema.json` – register request/response, heartbeat, event, config response, error.
- `schemas/mqtt/*.schema.json` – command, image-available, metadata, status. MQTT heartbeat and events reuse the REST schemas.
- `examples/<schema path>/{valid,invalid}-*.json` – every schema needs examples. `npm test` (Ajv 2020-12, ajv-formats) checks valid ones pass and invalid ones fail.
- `rest.md`, `mqtt.md` – endpoint and topic docs (status codes, QoS, retain, ACL, behaviour).
- `$id` base: `https://lcdcr.invalid/protocol/v1/` (reserved TLD; not fetched). Refs are relative.

## v1 decisions
- Auth: device token as `Authorization: Bearer` for REST and as MQTT password. MQTT username and client ID = device UUID. No device key pair or mTLS in v1.
- Pairing code: 8 Crockford base32 chars, shown `ABCD-1234`, case-insensitive, hyphen optional.
- Error codes are a closed enum; status per code in `rest.md`.
- `server_time` in register and config responses for clock sanity checks.
- MQTT: clean session false, LWT `status` offline retained. Server topics `image/available` and `metadata` retained.
- Ignore unknown: schemas do not set `additionalProperties: false`. Readers ignore fields they do not know, so new optional fields are backward compatible. Still add every field here first. Unknown enum values are not ignored: a device answers an unknown command type with `command_ack` `rejected`.

## Rules
- Version the API (`/api/v1`) and schemas.
- Change schemas here first, then update consumers.
- UUID is identity, not a credential.
- Pairing code travels only over verified HTTPS and is never logged.

## Notes
- Decided: JSON Schema for REST and MQTT payloads, plus markdown docs for MQTT topics. Keep payloads small for the Zero W.
