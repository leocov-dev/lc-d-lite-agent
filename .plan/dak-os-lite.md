# DAK OS Lite plan

A lightweight, read-only-root replacement for DAKboard's DAK OS, for Raspberry Pi Zero 2 W class devices. Edge only: no backend of our own. The display registers with and shows content from dakboard.com.

Reference: DAK OS 4.22 image, analyzed 2026-12-04 (findings below).

## Goals

1. **Performance first.** Lowest memory and CPU that can render a DAKboard page smoothly on 512 MB.
2. **Clean setup UX.** Captive portal sets Wi-Fi with no need to know the Pi's IP address. Registration automatic or near it.
3. **Seamless with dakboard.com.** Works as a DAKboard display, including bring-your-own-hardware integrations.
4. **Strict no-write.** Read-only root and boot; small `/data` partition; browser profile and cache in RAM.
5. **Maintainable.** Home/homelab OSS: owner can always get in (admin login, key-only SSH, `kiosk-overlay off`).

## Target

Raspberry Pi Zero 2 W, Raspberry Pi OS Lite 32-bit (trixie), HDMI. Original Zero W is a future stretch goal.

## What DAK OS does (4.22)

- Raspberry Pi OS with desktop, Chromium `--kiosk`, lighttpd + PHP for the setup/settings pages, writable root (`/var/www/config.json`, `id.txt`, `serial_num.txt`).
- Setup: hotspot QR code, then settings page QR code (needs the Pi's IP), Wi-Fi submitted from a phone.
- Registration: unassigned device (`private_url = http://localhost/welcome.php`) redirects its browser to `https://dakboard.com/link/DAKOS`. The server redirects back to `http://localhost/save_info.php?serial=…&id=…&location=https://….dakboard.com/…`, which stores `serial`, `id` and `private_url`.
- Check-in: cron runs `connect.php` every minute; it POSTs `serial_num`, `id`, `ip_addr`, release, device model, monitor model, Wi-Fi signal and config to `https://dakboard.com/api/2/devices/connect` (self-throttled to about 90 minutes). Reply: `assigned` + `display_url`, or `unassigned`.
- Weaknesses to avoid: TLS verification off, `--ignore-certificate-errors`, `id`/`serial` accepted from a query string, writable root.

Unknown: what the server does at `/link/DAKOS` and how it issues `serial`/`id`. To be captured together (see Open).

## Design

- **Display:** a browser rendering the DAKboard `display_url`. Candidates: Cog/WPE WebKit on DRM/KMS (no X or Wayland), or Chromium with profile/cache on tmpfs. Choose by a measured spike on the Zero 2 W (RAM, CPU, frame rate, startup).
- **Setup:** keep the captive portal (AP-only exclusive mode) for Wi-Fi. Registration should happen in or right after it, with minimal steps (options: portal redirects the phone to the DAKboard link page; Pi-hosted page; automatic).
- **Management portal:** on-device web UI for display orientation, resolution and similar settings, plus admin password. Reachable on the LAN after setup, protected.
- **Check-in agent:** small Go service that reports to DAKboard and applies the returned `display_url`.
- **Services stay independent:** portal must work even if the browser crashes.
- **Image:** pi-gen, dev and prod variants (existing `edge/image`).

## Reused from the PNG-relay design (in `main` history)

Portal (Wi-Fi/NM/captive DNS/SSH keys), image build (read-only root, `/data`, admin access, machine-id), hardware spike data in `zero-w-spike-results.md`.

Removed on this branch: backend server and capture worker, protocol schemas, MQTT agent, DRM renderer, hardware spikes, local dev stack, CI image workflow, the old project plan.

## Phases

Tracked in [phases.md](phases.md).

## Open

- Registration: capture the real `/link/DAKOS` and `/api/2/devices/connect` exchange; decide how serial/id are obtained; check terms for BYO hardware.
- Browser choice (spike).
- Management portal scope and auth.
- Update mechanism.
