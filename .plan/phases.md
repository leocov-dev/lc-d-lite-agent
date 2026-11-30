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
  - [ ] Confirm HDMI display and mini-HDMI cable available
- [ ] Set up Zero W dev hardware (Pi Zero W on hand)
  - [ ] Flash stock Raspberry Pi OS Lite 32-bit
  - [ ] Confirm HDMI output at 1920×1080
  - [ ] Confirm NetworkManager AP mode works on the onboard radio
- [ ] Early risk spikes on real hardware
  - [ ] Choose display path: framebuffer or DRM/KMS `edge/renderer`
  - [ ] Measure PNG download time, decode time, and display latency `edge/agent` `edge/renderer`
  - [ ] Confirm available RAM budget with OS running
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

**Milestone:** device boots reliably into a minimal custom environment.

## Phase 2: Wi-Fi provisioning

- [x] Setup access point via NetworkManager `edge/portal`
  - [x] Device-specific SSID (`Kiosk-Setup-XXXX`)
- [ ] Captive portal
  - [x] Wi-Fi scan and network selection
  - [x] Clear validation errors
  - [x] Detect first boot (no completed provisioning)
- [x] Persist Wi-Fi credentials in NetworkManager profile
- [ ] Normal client mode
- [ ] Recovery behavior
  - [ ] Retry saved network with backoff
  - [ ] Enter setup mode after configured Wi-Fi outage period
  - [ ] Keep Wi-Fi and retry when only the server is down
  - [ ] Preserve last working config when replacement fails
- [ ] Optional physical button or sequence to force setup mode
- [x] Portal runs independently of agent and renderer

**Milestone:** device configured with no SSH, keyboard, or manual file edits.

## Phase 3: Commissioning and registration

- [ ] Device identity `edge/portal`
  - [x] Generate and persist UUID v4
- [ ] Portal collects kiosk name, server URL, pairing code
  - [ ] Validate server reachable over HTTPS
- [x] Server pairing `backend/server`
  - [x] Pairing code: single-use, 15-30 min expiry, rate-limited, bound to account or group
  - [x] `POST /api/v1/devices/register`
  - [x] Issue individually revocable device credentials
  - [x] Device and pairing code records
- [ ] Persist issued credentials atomically `edge/portal`
  - [x] Write temp file, flush, rename
- [x] Do not mark commissioned until server accepts code
- [ ] Factory reset and recommissioning
- [x] Test server for end-to-end commissioning
- [ ] Time sync before TLS validation (NTP) `edge/image`
- [x] Dev-only `http://` server URL in portal (TLS is the reverse proxy's job) `edge/portal`

**Milestone:** newly provisioned device appears as registered in the management system.

**Initial dev target:** boot into AP, portal, collect config, save UUID, join Wi-Fi, register with test server, save credentials, reboot into read-only normal mode.

## Phase 4: Server communication

- [ ] MQTT broker setup with TLS `backend/server`
  - [ ] Broker interface: `verifyDevice`, publish/subscribe authorization, `revokeDevice`
  - [ ] Embedded Aedes implementation (default) with in-process auth hooks and persistence
  - [ ] Mosquitto implementation via dynamic security plugin (no mosquitto-go-auth, it is archived)
  - [ ] Embedded broker mode bundled with the backend
  - [ ] Mosquitto mode with token auth and ACLs
  - [ ] Per-device authentication and topic ACLs
- [ ] Device MQTT client over TLS `edge/agent`
  - [ ] Reconnect with backoff
- [ ] Heartbeat and online/offline status
- [ ] Command reception (restart, refresh, config change, force registration)
- [ ] Metadata and config synchronization
  - [ ] Server retains desired config and content version
  - [ ] Device fetches current state on reconnect
- [ ] Event and error reporting
- [ ] Admin view of device status `backend/server`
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
  - [ ] Decode PNG with libpng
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
  - [ ] Dockerfile and image build
  - [ ] Docker Compose example (server, optional Mosquitto, capture worker)
  - [ ] Kubernetes example manifests
  - [ ] Persistent volumes for DB, images, and browser profiles
  - [ ] Reverse proxy TLS example (Caddy) in Compose and Kubernetes examples
  - [ ] End-to-end TLS commissioning test against the proxy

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
