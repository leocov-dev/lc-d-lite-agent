# AGENTS.md

Agent-facing notes for this repo. Human overview is in [README.md](README.md).

## Status

Project **D-Lite** (branch `feature/dak-os-lite`): a lightweight alternative to DAKboard's DAK OS. Edge only, no backend of our own. Built and reusable (from `main`): `edge/image` (pi-gen dev and prod images, read-only root, `/data`, admin access, verified on the Zero 2 W) and `edge/portal` (captive portal, exclusive AP-only Wi-Fi setup; reworked for D-Lite: timezone and admin password, no registration). `edge/agent` (`d-lite-agent`): DAKboard link and check-in, Cog supervision, screen schedule, management portal on :80; run on the test Pi (old image plus packages), not yet from a freshly built D-Lite image. Not done: image rebuild and full flash-to-DAKboard test, hardening (Phase 7). Plan: `.plan/d-lite.md`. Phases: `.plan/phases.md`. Hardware data: `.plan/zero-w-spike-results.md` (from the old design; the PNG/DRM sections no longer apply). Read the plan before design decisions; do not contradict settled decisions without asking.

## Goal

Display a DAKboard page on a Pi Zero 2 W (512 MB) with the best performance possible, a clean setup UX, and seamless compatibility with the DAKboard website (including bring-your-own-hardware integrations). Performance is the primary goal.

## Architecture summary

- **Device:** one image for Pi Zero W, Zero 2 W, Pi 3, Pi 4 and Pi 5 (32-bit userland; v8 kernel on Pi 4/5). Optimize and test on the Zero 2 W (512 MB); other boards must boot and work, not be tuned for. Raspberry Pi OS Lite 32-bit (trixie), HDMI.
- **Agent:** one Go binary, `d-lite-agent` (`edge/agent`): DAKboard link and check-in now; browser supervision and the management portal later, as packages of the same process. Setup portal stays separate.
- **Display:** a browser renders the DAKboard `display_url` (a live public web page). This branch overrides the old "no browser" rule. Browser: Cog/WPE WebKit on DRM/KMS, chosen by a measured spike on the Zero 2 W (Chromium could not render the page; results in the plan). Resolution defaults to native, capped at 1920 wide; the user may pick any display mode (warn on low RAM, never block: larger Pis must work); orientation must match the DAKboard screen; never enable WebKit GPU painting (it hangs the Pi).
- **Filesystem:** read-only root and boot. Small writable `/data` only (Wi-Fi profiles, identity, DAKboard serial/id, settings). Browser profile, cache, logs and temp in RAM. Config writes: temp file, flush, atomic rename.
- **Setup:** NetworkManager; captive portal in exclusive AP-only mode (radio is AP or client, not both). Registration should be automatic or near it, in or right after the portal.
- **Registration (DAKboard):** `d-lite-agent` shows a link code on the display, the user enters it at dakboard.com, the agent stores `serial`/`id`/display URL in `/data/dakboard/identity.json` and checks in with `POST https://dakboard.com/api/2/devices/connect`. Protocol captured and documented in the plan.
- **Management portal:** planned on-device web UI (orientation, resolution, screen schedule, timezone, weekly updates, admin password, SSH keys, relink, reboot), served by `d-lite-agent` at `http://<device IP>/` (DAKboard's "View Device Settings" links there).
- **Language:** Go for all our edge code. The browser itself is a packaged C/C++ program (Cog/WPE), launched and supervised by `d-lite-agent`. Static `CGO_ENABLED=0 GOARCH=arm GOARM=6` builds. **No cgo without asking the owner first**, only when there is no alternative.
- **Audience:** home OSS project for tinkerers and homelabbers. Devices stay enterable: user `admin`, console/serial password (default `d-lite`), key-only SSH with keys from the setup portal, `d-lite-overlay off` for maintenance. Details in `edge/image/AGENTS.md`.

## Rules

- Setup portal must stay independent of the display so a browser crash cannot block recovery.
- Server (DAKboard) outage must never erase Wi-Fi credentials or trigger setup mode.
- Not in v1: audio/video, touch screens and A/B image updates (future features, listed in the README; v1 has weekly in-place `apt` updates, see `edge/image/AGENTS.md`). Not planned: factory-reset trigger. Do not invent DAKboard features we have not observed.
- Keep last working config until a replacement is validated.
- Never log link codes, DAKboard serial/id, display URLs, or Wi-Fi passwords.
- Naming: `dak`/`dakboard` only where code or docs refer to DAKboard itself (its API, site, credentials). Our own binaries, units, paths, SSIDs and other code names use `d-lite` (shell variables, which cannot hold a hyphen, use `DLITE_`). Human-readable text says "D-Lite" (a play on "delight"). Never write "TV": say "display". Not affiliated with DAKboard.
- Do not copy DAK OS weaknesses: verify TLS, no `--ignore-certificate-errors`, no unauthenticated writes of identity from query strings.
- Keep dev image (SSH, writable, verbose) separate from production image (read-only).
- Do not bypass DAKboard access controls. Use only behavior needed for compatible registration; flag anything that looks like it could violate DAKboard terms.

## Releases and version number

- The git tag sets the release version. Pushing `vMAJOR.MINOR.PATCH` (e.g. `v0.2.0`) runs `.github/workflows/release.yml`: it builds the prod image with `VERSION` set from the tag (no `v`) and creates a **draft** GitHub Release; the owner publishes it. Merges to `main` do not release.
- Never hard-code or bump a version in the source. The agent and portal get `VERSION` at build time (`-ldflags -X main.version`); local builds default to `0.0.0-dev`.
- DAKboard stores the agent's `release` as a two-decimal number, so the agent sends `MAJOR.MM` derived from the tag (`1.2.3` → `1.02`, patch dropped; `edge/agent/cmd/agent/release.go`). The minor must stay at most 99; the workflow rejects other tags.
- Details: `edge/image/AGENTS.md`, "CI".

## Repo layout

```text
.plan/              Plan, phases, hardware spike data
edge/               Runs on the Pi
  image/            OS image build (pi-gen), read-only setup, systemd units
  portal/           Captive portal for Wi-Fi setup (Go, `make test`, `make build-arm`)
  agent/            d-lite-agent: DAKboard link/check-in, browser, schedule, management portal (Go, `make test`, `make build-arm`)
```

Each folder has a `README.md` and `AGENTS.md`. Update this section as code is added .
