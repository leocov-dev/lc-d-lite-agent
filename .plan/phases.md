# Project Phases

Checklist of work. Tick items as they complete. Source design: [raspberry_pi_zero_w_kiosk_project_plan.md](raspberry_pi_zero_w_kiosk_project_plan.md).

Folder tags: `edge/image`, `edge/portal`, `edge/agent`, `edge/renderer`, `backend/server`, `backend/capture`, `protocol`.

## Phase 0: Foundations

- [ ] Resolve early open decisions
  - [x] Pick protocol schema format: JSON Schema + MQTT docs `protocol`
  - [x] Pick device auth: revocable device token `protocol`
  - [x] Pick portal implementation: custom Go service `edge/portal`
  - [x] Pick server language and framework: TypeScript / Node with NestJS `backend/server`
  - [x] Pick broker approach: pluggable. External Mosquitto, or embedded Node broker for dev and small deployments `backend/server`
  - [x] Pick deployment target: self-hosted Docker, with Compose and Kubernetes examples `backend/server`
  - [x] Pick admin UI: Vue + Quasar SPA, served by NestJS from the same container `backend/server`
  - [x] Pick embedded Node MQTT broker library: Aedes `backend/server`
  - [ ] Spike Mosquitto dynamic security plugin: runtime add/revoke of device users and ACLs, check default ACL behavior `backend/server`
  - [x] Confirm HDMI display and mini-HDMI cable available
- [x] Set up Zero W dev hardware (Zero 2 W `display-cast-relay-002`, same Wi-Fi chip as Zero W)
  - [x] Flash stock Raspberry Pi OS 32-bit (desktop edition for the spikes; replaced by the custom Lite image in Phase 1)
  - [x] Confirm HDMI output at 1920×1080
  - [x] Confirm NetworkManager AP mode works on the onboard radio (Spike 5)
- [ ] Early risk spikes on real hardware
  - [x] Choose display path: framebuffer or DRM/KMS `edge/renderer` (DRM/KMS, double-buffered dumb buffers, page flip; Spikes 2+3)
  - [ ] Measure PNG download time, decode time, and display latency `edge/agent` `edge/renderer`
    - [x] Decode and display latency on Zero 2 W: 130-200 ms typical, ~450 ms worst case, end to end (Spikes 2+3)
    - [ ] Download time over Wi-Fi (Spike 4 skipped 2026-11-29; measure with the real agent in Phase 5)
    - [ ] (Stretch, future) Repeat decode on an original Zero W (expect 2-4x slower)
  - [x] Confirm available RAM budget with OS running (313 MB of 424 MB available in normal mode)
- [x] Draft v1 protocol
  - [x] Registration request and response `protocol`
  - [x] Heartbeat, config, events endpoints `protocol`
  - [x] MQTT topics and payloads, including image-available `protocol`
- [ ] Repo tooling
  - [x] Cross-compile toolchain for armv6 (Zero W) `edge/agent` `edge/renderer`
  - [ ] Build and test scripts per unit
  - [ ] CI

## Phase 1: Base OS image

- [x] Build custom Raspberry Pi OS Lite 32-bit image (pi-gen) `edge/image`
- [x] Configure HDMI at 1920×1080
- [x] Remove unneeded services, no desktop
- [x] Partitioning
  - [x] Read-only root and boot
  - [x] Writable config partition
  - [x] Choose filesystem, mount options, permissions
- [x] RAM-backed `/tmp`, `/run`, logs, image buffers
- [x] Install NetworkManager
- [x] systemd service structure and ordering
- [x] Separate dev and production image builds
  - [x] Dev: SSH, writable, verbose logs
  - [x] Production: read-only, auto-start
- [x] Owner access on both variants: user `admin`, key-only SSH (keys from the portal), console password, `kiosk-overlay` maintenance toggle
- [x] systemd first-boot presets disabled (`disable *`), so a transient machine-id does not re-enable units each boot
- [x] Per-device machine-id: generated on first startup if none is present and kept in `/data` (initramfs hook `kiosk-machine-id`), so prod boots are no longer "first boots". No reset mode or command; deleting `/data/machine-id` gives a new one

**Milestone:** device boots reliably into a minimal custom environment.

## Phase 2: Wi-Fi provisioning

- [x] Setup access point via NetworkManager `edge/portal`
  - [x] Device-specific SSID (`Kiosk-Setup-XXXX`)
- [x] Captive portal
  - [x] Wi-Fi scan and network selection (loading screen until the first scan, dropdown plus "Other network")
  - [x] Clear validation errors
  - [x] Refill the form after a failed attempt; reuse Wi-Fi credentials that joined, pairing code dash optional
  - [x] Detect first boot (no completed provisioning)
- [x] Persist Wi-Fi credentials in NetworkManager profile
- [x] Normal client mode (promoted `kiosk-wifi` profile autoconnects after reboot)
- [ ] Recovery behavior (decided 2026-11-29: no outage threshold; recovery is a power cycle). **Deferred 2026-11-29 until the owner decides to build it**
  - [ ] After a drop in normal mode, retry the saved network indefinitely (NM autoconnect); never enter setup mode on a timer
  - [ ] At power-up on a commissioned device, if the saved network cannot be joined within a boot join window, start setup mode (recommissioning, portal with `-force`)
  - [ ] While in that setup mode, keep looking for the saved network and rejoin it if it appears (router slower than the Pi after a power cut)
  - [ ] Keep Wi-Fi and retry when only the server is down
  - [x] Preserve last working config when replacement fails (candidate profile, token written only after 201)
- [x] Force setup mode: power cycle the device where the saved network is unreachable (no button)
- [x] Portal runs independently of agent and renderer

**Milestone:** device configured with no SSH, keyboard, or manual file edits. Reached 2026-11-29.

## Phase 3: Commissioning and registration

- [x] Device identity `edge/portal`
  - [x] Generate and persist UUID v4
- [x] Portal collects kiosk name, server URL, pairing code
  - [x] Validate server reachable before registering (probe). Verified over real HTTPS 2026-11-29 against `https://kiosk.svc.skyline.family` (homelab Traefik, Let's Encrypt)
- [x] Server pairing `backend/server`
  - [x] Pairing code: single-use, 15-30 min expiry, rate-limited, bound to account or group
  - [x] `POST /api/v1/devices/register`
  - [x] Issue individually revocable device credentials
  - [x] Device and pairing code records
- [x] Persist issued credentials atomically `edge/portal`
  - [x] Write temp file, flush, rename
- [x] Do not mark commissioned until server accepts code
- [ ] Recommissioning: power cycle without a reachable network starts setup mode (see Phase 2 recovery). Full wipe is reflashing the card
- [x] Test server for end-to-end commissioning
- [x] Time sync before TLS validation (NTP) `edge/image` (portal waits for NTP on `https://` URLs; timesyncd clock file kept in `/data`)
- [x] Portal accepts `http://` and `https://` server URLs (TLS is the reverse proxy's job; homelab servers may be plain HTTP) `edge/portal`

**Milestone:** newly provisioned device appears as registered in the management system. Reached 2026-11-29.

**Initial dev target:** boot into AP, portal, collect config, save UUID, join Wi-Fi, register with test server, save credentials, reboot into read-only normal mode. Reached 2026-11-29 on the Zero 2 W.

## Phase 4: Server communication

- [ ] MQTT broker setup with TLS `backend/server`
  - [x] Broker interface: `verifyDevice`, publish/subscribe authorization, `revokeDevice`
  - [x] Embedded Aedes implementation (default) with in-process auth hooks and persistence (in-memory; retained state rebuilt from the DB at startup)
  - [ ] Mosquitto implementation via dynamic security plugin (no mosquitto-go-auth, it is archived)
  - [x] Embedded broker mode bundled with the backend
  - [ ] Mosquitto mode with token auth and ACLs
  - [x] Per-device authentication and topic ACLs
- [x] Device MQTT client over TLS `edge/agent` (Go, paho). Verified on the Zero 2 W 2026-11-30 against a real TLS proxy deployment: connect, heartbeat, config change, refresh, identify (rejected), restart (stand-in reboot command), offline on SIGTERM
  - [x] Reconnect with backoff
- [x] Heartbeat and online/offline status
- [x] Command reception (restart, refresh, config change via metadata, reregister; identify rejected until the renderer exists)
- [x] Metadata and config synchronization
  - [x] Server retains desired config and content version (content version: Phase 5)
  - [x] Device fetches current state on reconnect
- [x] Event and error reporting (boot, config_applied, command_ack; REST fallback while MQTT is down)
- [x] Agent from a built image (`stage-kiosk/05-agent`): systemd unit under the read-only root, real reboot on `restart` (2026-11-30)
- [ ] Agent starts right after commissioning (`kiosk-agent.path`) and `reregister` into setup mode, on hardware
- [ ] Admin view of device status `backend/server` (API done: `GET /admin/devices`, `GET /admin/devices/:uuid`; UI pending)
- [ ] Push the primary admin's password to devices after adoption (console/serial login as `admin`). Device writes the crypt hash to `/data/admin/password-hash`; `kiosk-admin-password.service` applies it at boot. Needs backend admin accounts (username always `admin`)

**Milestone:** server can monitor and command a device.

## Phase 5: Image delivery and display

- [ ] Server image hosting over HTTPS `backend/server`
  - [ ] `GET /api/v1/images/{id}`
  - [ ] Publish image-available notification (version, URL, size, SHA-256)
- [ ] Device image manager `edge/agent`
  - [ ] Download PNG into RAM
  - [ ] Verify size and SHA-256
  - [ ] Fetch latest image after every boot
- [ ] Renderer `edge/renderer`
  - [ ] Decode PNG with Go `image/png`; re-measure decode time on hardware against the libpng spike numbers
  - [ ] Convert to display pixel format
  - [ ] Render to back buffer, swap after successful decode
  - [ ] Placeholder before first image
  - [ ] Keep last good image on failure
- [ ] Agent to renderer interface (IPC, shared memory, or library)
- [ ] Report displayed image version and display status
- [ ] Choose update interval from Phase 0 measurements

**Milestone:** server updates the displayed image remotely without reboot.

## Phase 6: Website capture (server workstreams A and B)

Can run alongside Phases 3-5.

- [ ] Workstream A: website connections `backend/capture` `backend/server`
  - [ ] Website connection records and admin controls
  - [ ] Managed Chromium and Playwright worker
  - [ ] One isolated persistent browser profile per connection
  - [ ] Secure remote interactive browser view for login and setup
  - [ ] Detect expired sessions, mark as needing attention
  - [ ] Reauthentication workflow
  - [ ] Profile protection: access control, encryption where practical, delete and revoke
- [ ] Workstream B: capture and distribution
  - [ ] 1920×1080 viewport
  - [ ] Ready condition and delay settings
  - [ ] Optional preparation steps
  - [ ] PNG capture, validation, SHA-256
  - [ ] Scheduled and manual refresh
  - [ ] Retain last good capture on failure
  - [ ] Assign connections to kiosks or groups
  - [ ] Reuse one capture across assigned kiosks
  - [ ] Publish notification and serve image via Phase 5 path
- [ ] Concurrency limits and isolation from device API and broker
- [ ] Decide shared vs per-kiosk captures

**Milestones:**
- [ ] Admin creates a connection, logs in interactively, reopens later with session retained.
- [ ] Configured website captured and displayed on one or more kiosks with refresh updates.

## Phase 7: Production hardening

- [ ] Packaging and deployment `backend/server`
  - [x] Dockerfile and image build (`backend/server/Dockerfile`, GitHub Actions to `ghcr.io/leocov-dev/lc-display-cast-relay-server`, amd64 + arm64)
  - [ ] Docker Compose example (server, optional Mosquitto, capture worker)
  - [ ] Kubernetes example manifests
  - [ ] Persistent volumes for DB, images, and browser profiles
  - [ ] Reverse proxy TLS example (Caddy) in Compose and Kubernetes examples
  - [x] End-to-end TLS commissioning test against the proxy (2026-11-29: homelab Traefik on dante with a Let's Encrypt wildcard cert; NTP wait, OS trust store, recommissioning with `-force` to a new server, single Wi-Fi profile left)

- [ ] Power interruption tests
  - [ ] During commissioning
  - [ ] During config update
  - [ ] Repeated power cycles with read-only root
- [ ] Wi-Fi loss and recovery tests
- [ ] Management server outage tests
- [ ] Invalid and expired pairing code tests
- [ ] Large PNG transfer and decode tests
- [ ] Long-running memory and stability tests
- [ ] Verify no credentials in logs
- [ ] Security review
  - [ ] Pairing rate limits
  - [ ] Credential revocation
  - [ ] Browser profile storage
- [ ] Decide update mechanism: image replacement or app update
- [ ] Credential renewal and revocation procedure
- [ ] Deployment and flashing documentation

**Milestone:** production image flashed and deployed with no manual configuration.

## Parking lot

- [ ] Confirm kiosks only need snapshots. Interactive kiosk pages are out of scope and need a different architecture.
