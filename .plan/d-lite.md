# D-Lite plan

D-Lite: a lightweight, read-only-root alternative to DAKboard's DAK OS, for Raspberry Pi Zero 2 W class devices. Edge only: no backend of our own. The display registers as a DAKboard device and shows its screen from dakboard.com.

Not affiliated with DAKboard. See Naming.

Reference: DAK OS 4.22 image, analyzed 2026-12-04 (findings below).

## Goals

1. **Performance first.** Lowest memory and CPU that can render a DAKboard page smoothly on 512 MB.
2. **Clean setup UX.** Captive portal sets Wi-Fi with no need to know the Pi's IP address. Registration automatic or near it.
3. **Seamless with dakboard.com.** Works as a DAKboard display, including bring-your-own-hardware integrations.
4. **Strict no-write.** Read-only root and boot; small `/data` partition; browser profile and cache in RAM.
5. **Maintainable.** Home/homelab OSS: owner can always get in (admin login, key-only SSH, `d-lite-overlay off`).

## Target

One image for Pi Zero W, Zero 2 W, Pi 3, Pi 4 and Pi 5 (owner, 2026-12-05): Raspberry Pi OS Lite 32-bit userland (trixie), 32-bit kernel on Zero W / Zero 2 W / Pi 3, 64-bit v8 kernel on Pi 4 / Pi 5, HDMI. Performance is tuned and tested on the Zero 2 W; the Zero W (single ARMv6 core) boots the image but is not a performance target. Larger Pis with more RAM should work too: do not hard-limit settings by the Zero's memory; warn instead.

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
- Second layout (2026-12-05, "big calendar" screen on a new device): an older, smaller page (~9 KB) driven by `/js/mpanel.min.js`. It polls `/api/getUserOptionsVersion` every 120 s and reloads on a newer version or after `contentExpiration` (6 h). Each block refreshes itself in JS: clock every 1 s (when seconds are shown), calendar 15 min (premium; 60 min otherwise), to-do 15 min, weather 30 min, forecast 60 min, RSS fetch 30 min (titles rotate every 25 s), photo every `photoChange` (120 s here) with a 1 s fade. So **we never need to reload the page for fresh data**; real-world full reloads are about 4 a day plus one per screen edit.

`release` values: `lite-0.1` was accepted (same `assigned` reply), so we can report our own version instead of posing as DAK OS. But the account's Display Info then shows no Version (a real DAK OS device shows e.g. `3.54`). `release=0.1` then showed as Version `0.10`: the site stores a number with two decimals (like DAK OS `3.54`) and drops non-numeric values. So the agent must send `MAJOR.MM` (two-digit minor, e.g. `0.01`, `1.00`) for the account to show it correctly. Decided 2026-12-05: releases are semver tags (`vMAJOR.MINOR.PATCH`, pushed by hand; changed 2026-12-07 from automatic bumps on each merge to `main`); the agent sends `MAJOR.MM` derived from it (patch dropped, minor at most 99).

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

## Registration

**DAKboard device link (built: `edge/agent`).** The Pi appears in Displays & Devices like a DAK OS device. After Wi-Fi setup, `d-lite-agent` fetches a link code and the display shows it (local page `http://127.0.0.1:8090/`). The user enters it at dakboard.com from a phone. The agent's poll returns `serial`, `id` and the display URL, which it stores in `/data/dakboard/identity.json` (0600), then checks in. The setup portal's last page tells the user to look at the display for the code (the phone has left the setup network by then).

The agent validates what it stores (hex ids, https URL on dakboard.com) and verifies TLS on every call. It never logs the code, ids or display URL.

**Screen URL only (optional, later).** DAKboard's bring-your-own-hardware path: a private screen URL typed into the management portal and shown as is, without device registration. Only if someone needs it.

## Setup flow

1. First boot: Pi starts the `d-lite-setup-XXXX` access point; display shows join instructions.
2. Phone joins; captive portal opens.
3. Form: Wi-Fi network and password, timezone (defaults to the phone browser's timezone), admin password (required), optional SSH key.
4. Pi joins the Wi-Fi (AP-only exclusive mode; phone drops off). On failure the AP returns with the error. The last page says: look at the display for a link code.
5. display shows the DAKboard link code; user enters it at dakboard.com.
6. display switches to the DAKboard screen. "View Device Settings" in the account opens the management portal.

## Design

- **One agent binary (`d-lite-agent`, `edge/agent`).** DAKboard link and check-in (built), then display supervision and the management portal as packages of the same process: one Go runtime instead of three. The setup portal stays a separate binary.
- **Display:** a packaged browser (C/C++, not Go) launched and supervised by `d-lite-agent`.
  - Linked and DAKboard reachable: Cog starts directly on the display URL. Otherwise it starts on the agent's local page (setup instructions, link code, no connection); the agent checks every 5 s and restarts Cog on the display URL once it is available. No in-page navigation from the local page: after a cross-site navigation WebKit kept the old web process alive (~45 MB measured).
  - **Browser: Cog 0.18 / WPE WebKit 2.48 on DRM/KMS** (decided by the spike below; Chromium rejected).
  - Launch: `WEBKIT_SKIA_MSAA_SAMPLE_COUNT=0 cog --platform=drm -O renderer=gles,rotation=<N> --webprocess-failure=restart --enable-page-cache=false --bg-color=black <url>`, as the unprivileged `d-lite-display` user. The agent's systemd unit must not use `ProtectKernelTunables` or `RestrictSUIDSGID`: both break WebKit's bubblewrap sandbox. `rotation` counts 90° steps counter-clockwise (`3` = 90° clockwise, used for a portrait screen on a landscape display).
  - **Orientation must match the DAKboard screen's layout.** It is a performance setting, not cosmetic: a portrait screen shown landscape kept two cores busy and exhausted CMA.
  - Orientation is set in the management portal (0°, 90°, 180°, 270°), saved in `/data` (settings file, atomic write) so it persists across browser restarts and reboots, and applied by restarting Cog with the new `rotation`. A restart on change is acceptable. Check-in reports it in `config.screen_orientation`.
  - **Resolution:** default is the display's native (preferred EDID) mode, capped at 1920 pixels wide: if native is wider, use the best mode up to 1920 wide. The management portal lists every mode the display reports, and the user may choose any of them, even one likely to run out of memory: the portal shows a warning based on `MemTotal` and the mode's pixel count, but does not block it (larger Pis handle 4K). Saved in `/data` with the other settings and applied by restarting Cog (`COG_PLATFORM_DRM_VIDEO_MODE`). The image must stop forcing 1080p (`hdmi_mode=16` in `config.txt`, `video=HDMI-A-1:1920x1080@60D` in `cmdline.txt`); keep a 1080p fallback only when no EDID is read (display off or not connected at boot).
  - **Never set `WEBKIT_SKIA_ENABLE_CPU_RENDERING=0` (GPU painting):** it hung the Pi until the hardware watchdog reset it, 2 of 2 runs. Default CPU painting is stable.
  - Profile, cache and temp on tmpfs. No writes to root or `/data`.
  - Restarts: Cog restarted every day at midnight (local time), and when `MemAvailable` drops below about 80 MB; WebKit loses about 15 MB per full reload. The agent never reloads the page itself for fresh data (the page does that). Crash or hang: restart; the 1-minute hardware watchdog (systemd) resets the Pi if the whole system hangs.
  - Offline: once loaded, DAKboard's page keeps its content and shows its own banner; no banner of ours needed. At boot with no internet Cog starts on the agent's local page, which shows "no connection, retrying"; the agent switches to the display URL when it is reachable. Loss of internet never starts setup mode (flaky internet is common); only failure to join the saved Wi-Fi does (see Recovery).
  - No console blanking (`consoleblank=0`) and no visible cursor, even with a mouse attached.
- **Setup portal:** existing captive portal (AP-only exclusive mode) for Wi-Fi, plus timezone and admin password. `internal/register` and the old pairing-code/server fields are removed. The midnight browser restart uses the timezone set here.
- **Discovery:** DAKboard's "View Device Settings" links to the first IP the agent reports, so mDNS is optional. If added: `avahi-daemon` (masked in the image now) or a minimal Go responder.
- **Management portal (v1):** orientation, resolution (with memory warning), screen on/off schedule set on the device like DAK OS (built: off = CEC standby, best effort, then Cog stopped and DPMS off through `/sys/class/graphics/fb0/blank`; on = reverse. Cog has no DPMS control while it holds the display, and the test display does not answer CEC, so stopping Cog is the only method that works on every display. It also frees ~150 MB and the CPU. Open: whether DAKboard's online dot goes grey while Cog is stopped; the agent's hourly check-in continues), timezone, admin password, relink, reboot. Served at `http://<device IP>/` on port 80. LAN only, plain HTTP, protected by the admin password. LAN TLS deferred.
- **Services stay independent:** setup portal must work even if the agent or browser crashes.
- **Image:** pi-gen, dev and prod variants (existing `edge/image`).

## Browser spike (2026-12-04/05, Zero 2 W, 1920x1080 display, real DAKboard screen)

Setup: Raspberry Pi OS trixie, vc4-kms-v3d, CMA 256 MB, no swap, ~300-330 MB `MemAvailable` before the browser. Screen: "big calendar" portrait layout with clock (seconds), calendar, weather, photos. Harness samples `MemAvailable`, summed PSS, CMA free and CPU every 5 s; reloads via `cogctl reload` / DevTools.

**Cog vs Chromium (portrait, same screen):**

| | Cog (WPE) | Chromium 156 + cage |
|---|---|---|
| Load to "Loaded successfully" | 2-3 s, complete page | never rendered the full page |
| CPU once loaded | ~7% | 55-78%, never settles |
| `MemAvailable` | ~150-170 MB, flat | 30-50 MB, thrashing (5 s samples stalled up to 2 min) |
| Processes | 3 | 11-14 |
| Reloads | all succeed; ~15 MB lost per reload | half failed |

Chromium: no Vulkan driver, compositor animations stuck 60-74 s. Not viable on 512 MB.

**Orientation (Cog, portrait page):** landscape: ~50% CPU (WebProcess at ~200%), CMA free down to 0-10 MB, `MemAvailable` 218 -> 41 MB over 10 reloads. Portrait (`rotation=3`): ~7% CPU, flat.

**Where Cog's memory goes (portrait, idle):**

| Part | Size | Notes |
|---|---|---|
| Private (heap, JS) | ~83 MB | WebProcess 52, network 15, cog 16 |
| Shared library code | ~84 MB PSS | libWPEWebKit 44 MB, libLLVM 16 MB (pulled in by Mesa); file-backed, evictable |
| GPU buffer objects | ~72 MB | V3D 52 MB, binner 16 MB, scanout 4 MB |
| tmpfs (`Shmem`) | ~32 MB | includes the WebKit cache |

CPU: two `SkiaCPUWorker` threads (~10% of a core each) repaint for the 1 s clock; WebProcess ~2.5%. Turning off seconds on the DAKboard clock is the main idle-CPU lever (not yet measured). An idle run while the display was in standby showed 0% CPU: likely no vblank, no painting (not confirmed).

**Tuning matrix** (two runs each; memory used = `MemAvailable` before minus after; noise about ±15 MB):

| Setting | Used once loaded | Used after 3 reloads | Idle CPU | Verdict |
|---|---|---|---|---|
| default | 161 / 164 MB | 198 / 190 MB | 6-7% | baseline |
| `WEBKIT_SKIA_MSAA_SAMPLE_COUNT=0` | 150 / 149 | 190 / 179 | 7-8% | keep (~10-15 MB, renders correctly) |
| `WEBKIT_SKIA_CPU_PAINTING_THREADS=1` | 142 / 170 | 158 / 179 | 6-7% | inconclusive |
| `--doc-viewer` | 147 / 156 | 203 / 206 | 7% | drop (worse after reloads) |
| MSAA 0 + 1 thread + `--doc-viewer` + page cache off | 155 / 151 | 225 / 222 | 6% | drop |
| `WEBKIT_SKIA_ENABLE_CPU_RENDERING=0` | - | - | - | **hangs the Pi** (watchdog reset, 2 of 2) |

Single runs (one each, before the repeat): page cache off, `--web-mem-limit=120`, `JSC_useJIT=0`, CPU painting threads 0, forced CPU rendering: all within noise. Cog's own knobs do not shrink memory much; the remaining levers are the page (clock seconds), fewer system services, and browser restarts.

## Performance targets

| Metric | Target |
|---|---|
| `MemAvailable` with a DAKboard page loaded | >= 140 MB (measured ~150-170 MB with Cog, portrait) |
| Steady-state CPU | <= 10% (measured ~7% with a seconds clock) |
| Load to first DAKboard paint | <= 5 s after the browser starts (measured 2-3 s); boot to paint not yet measured |
| Photo transition smoothness | No visible stutter at 1080p (Cog portrait: looked smooth) |
| Memory growth | ~15 MB per full reload; midnight restart plus restart below ~80 MB `MemAvailable` |

## Reused from the PNG-relay design (in `main` history)

Portal (Wi-Fi/NM/captive DNS/SSH keys), image build (read-only root, `/data`, admin access, machine-id), hardware spike data in `zero-w-spike-results.md`.

Removed on this branch: backend server and capture worker, protocol schemas, MQTT agent, DRM renderer, hardware spikes, local dev stack, CI image workflow, the old project plan.

## System updates

Decided 2026-12-05 (owner): weekly in-place `apt` upgrade, on by default, Sunday 03:00 local, set in the management portal. The overlay is turned off for one boot (two reboots), so the SD card is written only then; progress shows on the console via the login prompt message. A/B image updates with rollback are a future feature. Details: `edge/image/AGENTS.md`, "Updates".

## Not planned

- Audio and video, touch screens: not in v1; listed as future features in the README (owner, 2026-12-05). Until then: no GStreamer, no volume control, no autoplay setup, no touch input.
- A factory-reset trigger (button, GPIO, boot file). The captive portal restores access when the device cannot join its saved Wi-Fi; relink is in the management portal.
- Features we have not seen in DAKboard's protocol (for example remote device actions): do not invent them.

## Naming

Project name: **D-Lite**, a play on "delight" (decided 2026-12-04; spelling 2026-12-05: `d-lite` in code, "D-Lite" in text, "display" never "TV"). "DAK OS" and "DAKboard" are DAKboard's names, not ours: use `dak`/`dakboard` only where code or docs refer to DAKboard itself (its API, its credentials, its site). Our binaries, units, pages and packages use `d-lite` (e.g. `d-lite-agent`). Describe the project as "works with DAKboard".

## Phases

Tracked in [phases.md](phases.md).

## Open

- DAKboard terms for bring-your-own hardware.
- Whether DAKboard accepts our honest `d-lite-agent/<version>` user agent (captures used browser-like agents).
- Screen schedule: does DAKboard show the device offline while the screen is off (Cog stopped)? CEC untested (test display does not acknowledge).
- mDNS: needed at all, and avahi vs Go responder.
- Management portal auth details and LAN TLS.
- Update mechanism (A/B root later).
- Recovery: failure to join the saved Wi-Fi at boot starts setup mode (decided on `main`, not built). Internet loss never does.
