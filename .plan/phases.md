# Project Phases

Checklist for `feature/dak-os-lite`. Tick items as they complete. Design: [dak-os-lite.md](dak-os-lite.md).

Folder tags: `edge/image`, `edge/portal`, `edge/display`, `edge/checkin`, `edge/manage`.

## Phase 0: Cleanup and plan
- [ ] Pick project name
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
- [ ] Spike: Cog/WPE (DRM/KMS) vs Chromium (cage) on Zero 2 W with a DAKboard page; GPU split 64 vs 128 MB `edge/display`
- [ ] Fill in performance targets in the plan from the spike
- [ ] Read-only browser setup (profile, cache, temp in RAM) `edge/display` `edge/image`
- [ ] Go display service: launch, watchdog, scheduled reload, offline banner `edge/display`
- [ ] Display service in the image, independent of the portal `edge/display` `edge/image`
- [ ] Orientation and resolution applied at boot `edge/display`

## Phase 4: Setup portal rework (registration Level 1)
- [ ] Replace `internal/register` and pairing/server fields with screen URL and timezone `edge/portal`
- [ ] Optional admin password field `edge/portal`
- [ ] mDNS hostname `kiosk-xxxx.local` (avahi vs Go responder) `edge/image`
- [ ] Final page and display show the management address `edge/portal` `edge/display`
- [ ] Verify on hardware: flash, set up from phone, DAKboard screen shows

## Phase 5: On-device management portal
- [ ] v1: orientation, resolution, screen on/off schedule, screen URL, timezone, admin password, reboot `edge/manage`
- [ ] Auth (admin password), LAN only `edge/manage`

## Phase 6: DAKboard device registration (Level 2)
- [ ] Capture the real `/link/DAKOS` and `devices/connect` exchange (with owner)
- [ ] Check DAKboard terms for BYO hardware
- [ ] On-display link flow and Pi-local endpoint storing serial/id/display URL `edge/checkin`
- [ ] Check-in service: report to DAKboard, apply `display_url`, verify TLS `edge/checkin`
- [ ] Verify the device appears and displays in a DAKboard account

## Phase 7: Hardening
- [ ] Update mechanism
- [ ] Recovery behavior (saved network lost at boot starts setup mode)
- [ ] Soak test on hardware
