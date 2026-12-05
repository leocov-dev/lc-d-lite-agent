# Project Phases

Checklist for `feature/dak-os-lite`. Tick items as they complete. Design: [d-lite.md](d-lite.md).

Folder tags: `edge/image`, `edge/portal`, `edge/agent`.

## Phase 0: Cleanup and plan
- [x] Pick project name: D-Lite
- [x] Remove backend, protocol, MQTT agent, renderer, spikes, local dev, CI
- [x] Rewrite README, AGENTS and plan for the new goal
- [x] Analyze DAK OS 4.22 image (registration, browser launch)

## Phase 1: Base image (done on main, reuse)
- [x] pi-gen dev and prod images, read-only root, `/data`, admin access `edge/image`
- [x] Verified on the Zero 2 W: reboot, persistence, no root writes

## Phase 2: Wi-Fi setup (done on main, reuse)
- [x] Captive portal, AP-only exclusive mode, NM, SSH keys `edge/portal`

## Phase 3: DAKboard link and check-in
- [x] Capture the real `/link/DAKOS`, link poll and `devices/connect` exchange (with owner)
- [x] `d-lite-agent`: link code, poll, identity in `/data`, check-in, unassigned/401 relink, outage keeps state `edge/agent`
- [x] Local link-code page for the display `edge/agent`
- [x] Agent in the image (`05-agent`; now a boot service, path unit removed) `edge/image`
- [x] Verify the honest `d-lite-agent/<version>` user agent against dakboard.com `edge/agent` (check-in accepted on the Pi, 2026-12-05)
- [ ] Run on the Zero 2 W: link, device appears with real IP, monitor, Wi-Fi `edge/agent` (check-in runs with a seeded identity; fresh link from the display and the DAKboard device view still to check)
- [ ] Check DAKboard terms for bring-your-own hardware

## Phase 4: Browser display
- [x] Spike: Cog/WPE (DRM/KMS) vs Chromium (cage) on Zero 2 W with a DAKboard page; memory over reloads; Cog tuning matrix. Result: Cog (see plan)
- [x] Fill in performance targets in the plan from the spike
- [x] Image: install cog (and WPE), drop Chromium; CMA/GPU settings `edge/image` (packages added; image not rebuilt yet)
- [x] Read-only browser setup (profile, cache, temp in RAM) `edge/agent` `edge/image`
- [x] Browser supervision in `d-lite-agent`: launch Cog on the local page with the plan's flags, restart at midnight and below ~80 MB `MemAvailable`, restart on crash `edge/agent` (launches DAKboard directly when linked and online, local page otherwise)
- [x] Orientation (Cog `rotation`) read from the settings file in `/data` at every Cog start; a change from the management portal is saved atomically, then Cog restarts `edge/agent` (verified on the Pi)
- [x] Resolution: native mode capped at 1920 wide by default; user-selected mode from settings via `COG_PLATFORM_DRM_VIDEO_MODE` `edge/agent` (user-selected mode not yet tried on hardware)
- [x] Image: stop forcing 1080p (`hdmi_mode`, `video=` in cmdline); 1080p only as no-EDID fallback; `consoleblank=0`; hidden cursor `edge/image`
- [x] Local "no connection, retrying" page when the display URL is unreachable at boot `edge/agent`
- [ ] Measure: clock without seconds (idle CPU), boot to first paint, 24 h run with real reload pattern

## Phase 5: Setup portal rework
- [x] Remove `internal/register` and pairing/server/name fields; add timezone and admin password `edge/portal`
- [x] Last page: "look at the display for a link code" `edge/portal`
- [ ] Verify on hardware: flash, set up from phone, link, DAKboard screen shows

## Phase 6: On-device management portal
- [x] v1 in `d-lite-agent` at `http://<device IP>/`: orientation, resolution (all EDID modes, memory warning, not blocked), screen on/off schedule (on device; CEC vs DPMS to test), timezone, admin password, relink, reboot `edge/agent` (schedule: Cog stopped + DPMS off via fbdev, verified; CEC best effort, test display does not answer)
- [x] Auth (admin password), LAN only `edge/agent`
- [ ] Optional: mDNS hostname; screen-URL-only mode

## Phase 7: Hardening
- [ ] Update mechanism
- [ ] Recovery behavior (saved network lost at boot starts setup mode)
- [ ] Soak test on hardware
