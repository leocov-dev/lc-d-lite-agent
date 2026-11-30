# Device agent (agent notes)

Human overview: [README.md](README.md). Project-wide rules: [../../AGENTS.md](../../AGENTS.md).

Scope: C++ process on the kiosk. Device manager and image manager combined for v1.

## Responsibilities
- Load identity and config, sync config with server.
- Registration and device-specific auth.
- MQTT over TLS: heartbeat, status, commands, metadata, image-available.
- HTTPS download of PNGs into RAM. Verify size and SHA-256.
- Hand validated image to renderer. Report displayed version.
- Fetch latest image after every boot (images are not persisted).

## Rules
- Server outage must not erase Wi-Fi credentials or trigger provisioning.
- Never send images over MQTT.
- No routine SD writes. Config writes: temp file, flush, atomic rename.
- No secrets in logs.
- Needs accurate time before TLS validation (NTP at startup).
- Reconnect with backoff.

## Notes
- Topics: `kiosk/{device_id}/{commands,status,heartbeat,image/available,metadata,events}`.
- Schemas live in `../../protocol/`.
- Phases 4 and 5 of the plan.
