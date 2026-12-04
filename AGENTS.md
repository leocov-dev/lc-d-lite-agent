# AGENTS.md

Agent-facing notes for this repo. Human overview is in [README.md](README.md).

## Status

Branch `feature/dak-os-lite`: a lightweight reimagining of DAKboard's DAK OS. Edge only, no backend of our own. Built and reusable (from `main`): `edge/image` (pi-gen dev and prod images, read-only root, `/data`, admin access, verified on the Zero 2 W) and `edge/portal` (captive portal, exclusive AP-only Wi-Fi setup). Not built: browser display, DAKboard registration/check-in, on-device management portal. Plan: `.plan/dak-os-lite.md`. Phases: `.plan/phases.md`. Hardware data: `.plan/zero-w-spike-results.md` (from the old design; the PNG/DRM sections no longer apply). Read the plan before design decisions; do not contradict settled decisions without asking.

## Goal

Display a DAKboard page on a Pi Zero 2 W (512 MB) with the best performance possible, a clean setup UX, and seamless compatibility with the DAKboard website (including bring-your-own-hardware integrations). Performance is the primary goal.

## Architecture summary

- **Device:** Raspberry Pi Zero 2 W only (original Zero W is a future stretch goal; do not optimize or test for it). Raspberry Pi OS Lite 32-bit (trixie), HDMI.
- **Display:** a browser renders the DAKboard `display_url` (a live public web page). This branch overrides the old "no browser" rule. Browser choice is open: Cog/WPE WebKit on DRM/KMS vs Chromium, decided by a measured spike.
- **Filesystem:** read-only root and boot. Small writable `/data` only (Wi-Fi profiles, identity, DAKboard serial/id, settings). Browser profile, cache, logs and temp in RAM. Config writes: temp file, flush, atomic rename.
- **Setup:** NetworkManager; captive portal in exclusive AP-only mode (radio is AP or client, not both). Registration should be automatic or near it, in or right after the portal.
- **Registration (DAKboard), two levels:** Level 1 (build first): user enters a DAKboard private screen URL in the setup portal. Level 2 (after capture with the owner): device registers as a DAKboard device via `/link/DAKOS` and checks in with `POST https://dakboard.com/api/2/devices/connect`. Details in the plan.
- **Management portal:** planned on-device web UI (orientation, resolution, screen schedule, screen URL, timezone, admin password, reboot), reached at `http://kiosk-xxxx.local` (mDNS).
- **Language:** Go for all our edge code. The browser itself is a packaged C/C++ program (Cog/WPE or Chromium), launched by a Go service. Static `CGO_ENABLED=0 GOARCH=arm GOARM=6` builds. **No cgo without asking the owner first**, only when there is no alternative.
- **Audience:** home OSS project for tinkerers and homelabbers. Devices stay enterable: user `admin`, console/serial password (default `kiosk`), key-only SSH with keys from the setup portal, `kiosk-overlay off` for maintenance. Details in `edge/image/AGENTS.md`.

## Rules

- Setup portal must stay independent of the display so a browser crash cannot block recovery.
- Server (DAKboard) outage must never erase Wi-Fi credentials or trigger setup mode.
- Keep last working config until a replacement is validated.
- Never log tokens, serial/id secrets, or Wi-Fi passwords.
- Do not copy DAK OS weaknesses: verify TLS, no `--ignore-certificate-errors`, no unauthenticated writes of identity from query strings.
- Keep dev image (SSH, writable, verbose) separate from production image (read-only).
- Do not bypass DAKboard access controls. Use only behavior needed for compatible registration; flag anything that looks like it could violate DAKboard terms.

## Repo layout

```text
.plan/              Plan, phases, hardware spike data
edge/               Runs on the Pi
  image/            OS image build (pi-gen), read-only setup, systemd units
  portal/           Captive portal for Wi-Fi setup (Go, `make test`, `make build-arm`)
```

Each folder has a `README.md` and `AGENTS.md`. Update this section as code is added (planned: `edge/display`, `edge/checkin`, `edge/manage`).
