# DAK OS Lite plan

A lightweight, read-only-root alternative to DAKboard's DAK OS, for Raspberry Pi Zero 2 W class devices. Edge only: no backend of our own. The display shows content from dakboard.com and, later, registers as a DAKboard device.

"DAK OS Lite" is a working name. See Naming.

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
- Setup: hotspot QR code, then settings page QR code (needs the Pi's IP), Wi-Fi and timezone submitted from a phone. Timezone entry is required (`require_tz.sem`).
- Registration: unassigned device (`private_url = http://localhost/welcome.php`) redirects its own browser to `https://dakboard.com/link/DAKOS`. The server redirects back to `http://localhost/save_info.php?serial=…&id=…&location=https://….dakboard.com/…`, which stores `serial`, `id` and `private_url`.
- Check-in: cron runs `connect.php` every minute; it POSTs `serial_num`, `id`, `ip_addr`, release, device model, monitor model, Wi-Fi signal and config to `https://dakboard.com/api/2/devices/connect` (self-throttled to about 90 minutes). Reply: `assigned` + `display_url`, or `unassigned`.
- Screen schedule: `dakos-sleep.timer` turns the display on and off on a schedule.
- Weaknesses to avoid: TLS verification off, `--ignore-certificate-errors`, `id`/`serial` accepted from a query string, writable root.

### Link flow (captured 2026-12-04, verified against a real account)

A device-code flow. No device login, cookie or session; the code is the only handle.

1. `GET https://dakboard.com/link/DAKOS` returns HTML with a new 6-character link code (A-Z0-9) embedded in the page script.
2. The page polls `GET https://dakboard.com/api/2/link?code=XXXXXX` every 5 s (60 times), then every 10 s (60 times), about 15 min in all, then shows "Code Expired". Pending reply: `{"result":404}` (HTTP 200, `text/html` content type).
3. The user enters the code at dakboard.com, Displays & Devices: **Add** (new device) or **Link with Device or TV** (existing device).
4. The poll returns `{"result":200,"serial":"<8 hex>","id":"<12 hex>","location":"https://dakboard.com/<path>/uuid/<id>"}`. DAK OS then navigates to `http://127.0.0.1/save_info.php?serial=…&id=…&location=…` to store them.

The test link succeeded on the 7th poll (~35 s). `serial` and `id` are device credentials: store in `/data` (0600), never log.

Our version needs no browser for this: a Go service fetches the code, shows it on HDMI and on the portal's final page, polls, and stores the result directly.

### Check-in (captured 2026-12-04)

`POST https://dakboard.com/api/2/devices/connect`, form-encoded: `serial_num`, `id`, `ip_addr`, `release`, `device_model`, `monitor_model`, `wifi_strength`, `config` (JSON, no Wi-Fi secrets). Sent once with TLS verified and DAK OS's user agent. Reply (HTTP 200, `application/json`):

```json
{"status":"ok","data":{"status":"assigned","display_url":"https://dakboard.com/<path>/uuid/<id>"}}
```

Right after linking, `display_url` equals the link `location`. The reply carries no commands: remote changes (screen reassignment) reach the device only through `display_url` on a later check-in. DAK OS checks in every 90 min (cron every minute, self-throttled; forced at boot). We can check in more often if DAKboard is fine with it. Other replies (captured 2026-12-04):

| Case | HTTP | Body |
|---|---|---|
| Device deleted in the account | 200 | `{"status":"ok","data":{"status":"unassigned"}}` |
| `serial`/`id` never issued | 401 | `{"status":"error","code":401,"message":"Invalid serial number or ID"}` |

So a deleted device keeps valid credentials but is `unassigned`; DAK OS then wipes `serial`/`id` and shows the link screen again. Our check-in service should do the same on `unassigned`. On 401, treat the credentials as bad and relink. On network errors or 5xx, keep everything and the last `display_url` (a DAKboard outage must not blank the screen or drop the identity).

Identity and reassignment (captured 2026-12-04):

- Each **Add** with a new link code issues a new `serial`, `id` and `location`. The `uuid` in `location` identifies the device, not the screen.
- After assigning a different screen to the device in the account, check-in still returned the same `display_url`. Screen choice is resolved server-side behind the per-device URL; the DAKboard site says a change "may take 1-2 minutes to refresh", so the display page itself polls for it. Check-in matters mainly for detecting `unassigned`; the browser must run the page's JavaScript for screen changes to appear, with our scheduled reload as a fallback.

Display page (one GET, 2026-12-04):

- `display_url` returns the assigned screen directly: HTML ~46 KB, no redirect, no iframe, sets a `PHPSESSID` session cookie, `Cache-Control: no-store`. Libraries: jQuery 3.6, Bootstrap 3.4, moment + moment-timezone, Chart.js 2.8, progressbar; per-block JS (photos, calendar, schedules) polls block endpoints.
- Change detection: every 120 s the page calls `GET /api/2/screens/<screen id>/version` and calls `location.reload()` when the version is newer than the one rendered, or when the content has expired. A 404 reloads only after expiry. Other errors: after an hour past expiry it shows its own "offline" banner and keeps the old content.
- The layout can be locked to a fixed size ("Strict-Scale", 1200x1920 portrait in the test account), so orientation must match the screen's layout.
- Implications: the browser needs JS, cookies (in RAM is fine) and timezone data, and must survive repeated full reloads without leaking. DAKboard already handles screen changes and offline state, so our display service does not need its own banner; the scheduled reload is a backstop only.

`release` values: `lite-0.1` was accepted (same `assigned` reply), so we can report our own version instead of posing as DAK OS. But the account's Display Info then shows no Version (a real DAK OS device shows e.g. `3.54`). `release=0.1` then showed as Version `0.10`: the site stores a number with two decimals (like DAK OS `3.54`) and drops non-numeric values. Our release scheme must be `MAJOR.MM` (two-digit minor, e.g. `0.01`, `1.00`) for the account to show it correctly.

Display Info in the account (compared with a real DAK OS device, 2026-12-04):

| Field | Source |
|---|---|
| Device Type | "Customer Device" for both |
| Display URL | `https://dakboard.com/display/uuid/<id>`, per device |
| Serial Number | `serial` |
| ID | `id` shown with a `dev_` prefix |
| IP Address(es) | `ip_addr`; the real device sends `hostname -I` (space-separated IPv4 and IPv6), and each address is listed |
| Last Connect | time of the last check-in |
| Display Device | `monitor_model` (blank shows "—") |
| WiFi Strength | `wifi_strength` (dBm) as bars |
| Version | `release`, stored as a number with two decimals (`0.1` shows as `0.10`); non-numeric values are not shown |
| **View Device Settings** | links to `http://<first IP>/`, the on-device settings page |

**Online dot (verified 2026-12-04):** the green "online" dot in Displays & Devices comes from the display page's polling, not from check-in (a real device showed green with its last check-in an hour old). A test device that had checked in but never ran the page stayed grey. It turned green within about a minute of loading `display_url` once (session cookie) and polling `GET /api/2/screens/<screen id>/version` with that session; no JavaScript or rendering needed. So a browser that keeps the page open gives the dot for free. Not yet measured: how long after polling stops the dot goes grey.

So the management portal should be served at `http://<device IP>/` (port 80, root path): the DAKboard account links straight to it, which also solves discovery for anyone on the same LAN. Send real IPs (all of them), the HDMI monitor name from EDID, and the real Wi-Fi signal.

Also in the account shows up, and what DAKboard shows for the device (IP, model, last seen).

## Registration: two levels

**Level 1: screen URL (build first).** DAKboard's bring-your-own-hardware path is a private screen URL opened in any browser. The setup portal takes a "DAKboard screen URL" next to Wi-Fi; the Pi joins and shows it. No undocumented API, no terms risk. The URL can be changed later in the management portal.

**Level 2: DAKboard device.** The Pi appears under Devices on dakboard.com and its screen can be reassigned remotely. Needs `/link/DAKOS` and `/api/2/devices/connect`. Flow (link step verified, see Link flow): after Wi-Fi setup a Go service fetches a link code and shows it on the TV and on the portal's final page; the user enters it on dakboard.com from a phone; the service's poll returns `serial`, `id` and the screen URL, which it stores in `/data`. A Go check-in service then reports to DAKboard and applies the returned `display_url`.

Level 2 must validate what it stores (DAKboard-only HTTPS URL, hex ids) and verify TLS on every call.

## Setup flow (Level 1)

1. First boot: Pi starts the `Kiosk-Setup-XXXX` access point; display shows join instructions.
2. Phone joins; captive portal opens.
3. Form: Wi-Fi network and password, DAKboard screen URL, timezone (defaults to the phone browser's timezone), optional admin password and SSH key.
4. Pi joins the Wi-Fi (AP-only exclusive mode; phone drops off). On failure the AP returns with the error.
5. Final page and the display both show the management address (`http://kiosk-xxxx.local`).
6. Display loads the screen URL.

## Design

- **Display:** a packaged browser (C/C++, not Go) launched and supervised by a Go service.
  - Candidates: Cog/WPE WebKit on DRM/KMS (no X or Wayland), or Chromium under the `cage` Wayland compositor. Also test GPU memory split (64 vs 128 MB); both composite on the GPU.
  - Profile, cache and temp on tmpfs. No writes to root or `/data`.
  - Watchdog: restart on crash or hang; scheduled reload (DAKboard pages run for weeks and leak).
  - Offline: keep the last page up with a small banner, never blank.
- **Setup portal:** existing captive portal (AP-only exclusive mode) for Wi-Fi, plus the screen URL and timezone fields. `internal/register` and the old pairing-code/server fields are replaced.
- **Discovery:** mDNS hostname `kiosk-xxxx.local` so the phone can reach the Pi after setup without an IP address. Needs `avahi-daemon` (currently masked in the image) or a minimal Go mDNS responder.
- **Management portal (v1):** orientation, resolution, screen on/off schedule (HDMI/CEC), screen URL, timezone, admin password, reboot. Served at `http://<device IP>/` on port 80, because DAKboard's "View Device Settings" link points there. LAN only, plain HTTP, protected by the admin password. LAN TLS deferred.
- **Services stay independent:** setup portal must work even if the browser crashes.
- **Image:** pi-gen, dev and prod variants (existing `edge/image`).

## Performance targets (fill in from the browser spike)

| Metric | Target |
|---|---|
| Free RAM with a DAKboard page loaded | TBD (no swap; must stay well clear of OOM) |
| Steady-state CPU | TBD |
| Boot to first DAKboard paint | TBD |
| Photo transition smoothness | No visible stutter at 1080p |
| Browser RSS growth over 24 h | TBD (sets reload interval) |

## Reused from the PNG-relay design (in `main` history)

Portal (Wi-Fi/NM/captive DNS/SSH keys), image build (read-only root, `/data`, admin access, machine-id), hardware spike data in `zero-w-spike-results.md`.

Removed on this branch: backend server and capture worker, protocol schemas, MQTT agent, DRM renderer, hardware spikes, local dev stack, CI image workflow, the old project plan.

## Naming

"DAK OS" is DAKboard's product name. Publishing as "DAK OS Lite" could read as an official DAKboard product. Proposal: a neutral project name, described as "works with DAKboard". Undecided.

## Phases

Tracked in [phases.md](phases.md).

## Open

- Project name.
- Registration Level 2: link step captured; still capture the `/api/2/devices/connect` check-in; check DAKboard terms for BYO hardware.
- With link this simple, reconsider whether Level 1 (manual screen URL) is still worth building first.
- Browser choice and performance targets (spike).
- mDNS: avahi vs Go responder.
- Management portal auth details and LAN TLS.
- Update mechanism (A/B root later).
- Recovery: saved network missing at boot starts setup mode (decided on `main`, not built).
