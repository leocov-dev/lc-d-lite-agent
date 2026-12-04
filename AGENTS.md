# AGENTS.md

Agent-facing notes for this repo. Human overview is in [README.md](README.md).

## Status

Early development: `protocol/` v1 and `backend/server` pairing API built. `edge/portal` exclusive AP-only mode built and commissioned the Zero 2 W end to end; `edge/image` builds dev and prod images (pi-gen in Docker, `edge/image/build.sh`), prod image passed the first milestone on the Zero 2 W (commissioning, reboot into read-only root, `/data` and Wi-Fi persist, no root writes, SSH/serial owner access, `kiosk-overlay` round trip); `backend/server` embedded MQTT broker (Aedes: device auth, ACLs, online/offline, heartbeats, events, commands, config metadata) built and tested, MQTT over TLS through a TCP TLS proxy verified end to end; `edge/agent` (Go) built, verified on the Zero 2 W over TLS (not yet from a built image); renderer not started. Hardware spike results in `.plan/zero-w-spike-results.md`. Source of truth: `.plan/raspberry_pi_zero_w_kiosk_project_plan.md`. Read it before making design decisions. Do not contradict its settled decisions without asking.

## Architecture summary

- **Kiosk device:** Raspberry Pi Zero W (512 MB RAM, 2.4 GHz Wi-Fi only), Raspberry Pi OS Lite 32-bit, HDMI 1920×1080. Target is the Zero 2 W only (decided 2026-12-01). Original Zero W (ARM11) support is a future stretch goal; do not optimize or test for it. "Zero W" in this repo means the Zero 2 W unless stated.
- **Kiosk is a display appliance.** It shows PNG snapshots. It does not run a browser, and stores no website credentials, cookies, or profiles.
- **Modes:** commissioning (setup AP + captive portal, first boot/recovery only) and normal (Wi-Fi client, MQTT, HTTPS).
- **Wi-Fi:** NetworkManager. Setup AP runs in exclusive AP-only mode (radio is AP or client, not both).
- **Identity:** UUID v4 generated on first boot (not a secret). Auth via a revocable device token issued after one-time pairing code (no key pair, no mTLS).
- **Comms:** MQTT over TLS for commands/status/notifications. HTTPS for PNG download and config. Never send images over MQTT.
- **Image path:** MQTT image-available (version, URL, size, SHA-256) → HTTPS download into RAM → verify → PNG decode → back buffer → swap → report version.
- **Filesystem:** read-only root and boot. Small writable config area only (device.json, NM profile, identity keys, provisioning state). Images, logs, temp files in RAM. Config writes: temp file, flush, atomic rename.
- **Device software:** Go throughout: agent (device manager + image manager, one process), separate display renderer (DRM/KMS), separate provisioning portal, systemd.
- **Server:** device registry, pairing codes, MQTT broker, image hosting, plus website-management subsystem (Chromium + Playwright persistent contexts, one isolated profile per website connection, capture to PNG, assign to kiosks/groups).

## Rules from the plan

- Provisioning portal must stay independent of the display app so a display crash cannot block recovery.
- Server outage must never erase Wi-Fi credentials or trigger provisioning mode.
- Keep last working config until a replacement is validated.
- Pairing codes: single-use, time-limited, rate-limited, never logged.
- Device token stays on device, never logged. Tokens individually revocable; only hashes stored server-side.
- No credentials or cookies in logs or on kiosks. Browser profiles are sensitive; isolate, restrict, and allow deletion.
- Do not bypass website access controls or anti-bot protections. MFA done interactively by an admin.
- Keep dev image (SSH, writable, verbose) separate from production image (read-only).
- Server keeps last good image so a failed capture does not blank the kiosk.

## Phases

Tracked as a checklist in `.plan/phases.md`. Tick items there as work completes.

1. Base OS image
2. Wi-Fi provisioning
3. Commissioning and registration
4. Server communication (MQTT)
5. Image delivery and display
6. Production hardening

Server workstreams A (website connections) and B (capture and distribution) run in parallel.

First milestone: commissioning flow works on real Zero W hardware (portal, Wi-Fi, UUID, registration against a test server, persisted credentials, reboot into read-only normal mode). Do not build MQTT or display before it is reliable.

## Decisions made

- Server: TypeScript / Node with NestJS. Node >= 24, TypeScript 7.
- Server DB: SQLite or PostgreSQL, chosen by config, via Kysely. Portable schema (text/integer only).
- Broker: pluggable. Support external Mosquitto, and an embedded Node broker bundled with the backend for local dev and small deployments. Same auth model and topics either way.
- Deployment: self-hosted Docker container first. Ship Docker Compose and Kubernetes examples.
- Embedded broker: Aedes (MQTT 3.1.1 only, fine for the Zero W). Mosquitto is the alternative behind the same broker interface.
- Admin UI: Vue + Quasar SPA, served by NestJS so the API, UI, and embedded broker run in one container.
- Device auth: revocable device token issued at pairing (no mTLS for now).
- Audience: home OSS project for tinkerers and homelabbers, not a commercial appliance. Devices stay enterable: user `admin`, console/serial password (default `kiosk`, later replaced by the backend's primary admin password via `/data/admin/password-hash`), key-only SSH with keys from the setup portal, `kiosk-overlay off` for maintenance. Details in `edge/image/AGENTS.md`.
- Protocol schemas: JSON Schema for REST and MQTT payloads, plus MQTT topic docs.
- Portal: custom Go service.
- Recovery (deferred, not built; the owner decides when): no outage timer and no reset button. A device that cannot join its saved network at power-up starts setup mode (recommissioning) and keeps watching for the saved network; while running it retries forever. Server outages never trigger setup mode. Full wipe is reflashing.
- Machine-id: one per device, created on first startup and kept in `/data/machine-id` (initramfs hook); no reset command, deleting the file gives a new one.
- Edge language: Go for all edge code (portal, agent, renderer; decided 2026-11-30). Static `CGO_ENABLED=0 GOARCH=arm GOARM=6` builds. **No cgo without asking the owner first**, and only when there is no alternative. PNG via `image/png` (whole image in memory and slower decode are accepted). C/C++ only in `edge/spikes/`.
- Display: DRM/KMS (vc4), two dumb buffers with page flips, XRGB8888; decode row by row into the back buffer and flip only after a full decode. Not `/dev/fb0` (16 bpp, no flip). Spikes 2+3 in `.plan/zero-w-spike-results.md`.
- Wi-Fi: exclusive AP-only setup mode. Concurrent AP + client (virtual `uap0`) is not implemented for now; revisit only if the phone drop during validation is a real problem.
- TLS: terminated by a reverse proxy with a publicly trusted cert. Server runs plain HTTP behind it (`TRUST_PROXY`). No custom CA on devices. End-to-end HTTPS commissioning verified against a real proxy deployment.

## Open decisions

Boot join window length, app update mechanism, shared vs per-kiosk captures. See plan sections 15 and 17.

## Repo layout

```text
.plan/              Project plan
edge/               Runs on the Zero W
  image/            OS image build (pi-gen), read-only setup, systemd units
  portal/           Provisioning captive portal (Go, `make test`, `make build-arm`)
  agent/            Device agent, Go (device manager + image manager)
  renderer/         Display renderer, Go (DRM/KMS)
  spikes/           Throwaway hardware spikes (see .plan/zero-w-spikes.md)
backend/            Runs off-device
  server/           Management server (registry, pairing, MQTT, image hosting, admin UI)
  capture/          Website capture worker (Chromium + Playwright)
protocol/           Shared REST and MQTT schemas
localdev/           Docker Compose stack for local dev dependencies (Postgres)
.github/workflows/  CI: server image to ghcr.io
```

Each folder has a `README.md` and `AGENTS.md`. Update this section as code is added.
