# Project Phases

Checklist for `feature/dak-os-lite`. Tick items as they complete. Design: [dak-os-lite.md](dak-os-lite.md).

Folder tags: `edge/image`, `edge/portal`, `edge/display`, `edge/checkin`, `edge/manage`.

## Phase 0: Cleanup and plan
- [x] Remove backend, protocol, MQTT agent, renderer, spikes, local dev, CI
- [x] Rewrite README, AGENTS and plan for the new goal
- [x] Analyze DAK OS 4.22 image (registration, browser launch)

## Phase 1: Base image (done on main, reuse)
- [x] pi-gen dev and prod images, read-only root, `/data`, admin access `edge/image`
- [x] Verified on the Zero 2 W: reboot, persistence, no root writes
- [ ] Remove old `kiosk-agent` references from docs/units if any remain `edge/image`

## Phase 2: Wi-Fi setup (done on main, reuse)
- [x] Captive portal, AP-only exclusive mode, NM, SSH keys `edge/portal`

## Phase 3: Browser display
- [ ] Spike: Cog/WPE vs Chromium on Zero 2 W with a DAKboard page (RAM, CPU, fps, startup) `edge/display`
- [ ] Read-only browser setup (profile and cache in RAM, no writes to root) `edge/display` `edge/image`
- [ ] Display service in the image, independent of the portal `edge/display` `edge/image`
- [ ] Orientation and resolution applied at boot `edge/display`

## Phase 4: DAKboard registration
- [ ] Capture the real registration and check-in exchange (with owner)
- [ ] Decide flow: automatic in portal, redirect, or Pi-hosted page
- [ ] Replace `internal/register` and form fields in the portal `edge/portal`
- [ ] Check-in service: report to DAKboard, apply `display_url` `edge/checkin`
- [ ] Verify a device appears and displays in a DAKboard account

## Phase 5: On-device management portal
- [ ] Scope: orientation, resolution, admin password, others `edge/manage`
- [ ] Auth and LAN exposure rules `edge/manage`

## Phase 6: Hardening
- [ ] Update mechanism
- [ ] Recovery behavior (saved network lost at boot starts setup mode)
- [ ] Soak test on hardware
