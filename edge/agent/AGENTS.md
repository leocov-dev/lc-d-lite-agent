# d-lite-agent (agent notes)

Human overview: [README.md](README.md). Project-wide rules: [../../AGENTS.md](../../AGENTS.md). Protocol and display design: `.plan/d-lite.md`.

## Status
Built, unit-tested (`make test`, `-race`) and run on the test Zero 2 W (old kiosk image plus `cog`, `v4l-utils`, the `d-lite-display` user): link, check-in, Cog supervision (direct DAKboard launch, rotation from settings), management portal (first password, login, settings, orientation change restarting Cog), screen schedule (Cog stopped and DPMS off, back on). Not yet run from a freshly built D-Lite image. CEC is untested: the test display does not acknowledge CEC.

## Stack
- Go, pinned in repo `mise.toml`. Stdlib only, no cgo. `make build-arm` gives a static `CGO_ENABLED=0 GOARCH=arm GOARM=6` binary (~10 MB).
- Module `lcdcr/edge/agent`. Binary and unit: `d-lite-agent`. Runs as root (port 80, `timedatectl`, `/data`, fbdev blank); the browser runs as `d-lite-display`.
- `VERSION` is semver `MAJOR.MINOR.PATCH` (the release tag without `v`; default `0.0.0-dev`). Shown on the settings page and in the user agent. DAKboard stores `release` as a two-decimal number, so the agent sends `MAJOR.MM` (`cmd/agent/release.go`: minor zero-padded, patch dropped, `1.2.3` is `1.02`); other values (dev, pre-release, minor > 99) send `0.00`.

## Layout
- `cmd/agent/` – flags, wiring, check-in config, timezone apply.
- `internal/dakboard/` – client: `NewLinkCode` (`GET /link/DAKOS`), `PollLink` (`/api/2/link?code=`), `Connect` (`POST /api/2/devices/connect`). `ErrInvalidCredentials` on 401. Validates hex serial/id and https dakboard.com display URLs.
- `internal/identity/` – `/data/dakboard/identity.json` (0600, dir 0700, atomic).
- `internal/linker/` – lifecycle state machine; `State()` snapshot plus change channel; `Relink()` forgets the identity and issues a new code.
- `internal/settings/` – `/data/d-lite/settings.json` (orientation, video mode, timezone, schedules). Cached; `Get` returns a change channel; `Reload` rereads after the setup portal wrote it.
- `internal/display/` – `Cog.Spec` (launch args and env), `ExecLauncher` (as `d-lite-display`, own process group, output discarded: it contains the URL), `Supervisor` (restart rules below), `Modes`/`AutoMode`/`MemoryWarning` (EDID modes from sysfs), `ScreenOn` (DAK OS schedule algorithm), `Scheduler`, `CEC`, `Screens`, `FBBlank`.
- `internal/console/` – text console: writes the login prompt message to `/run/d-lite/issue` (the image links `/etc/issue.d/d-lite.issue` there): setup Wi-Fi name while setup is pending, link code while linking, `Settings: http://\4/` otherwise; runs `/sbin/agetty --reload` after each change (unit has `ReadWritePaths=-/run/agetty.reload`). Writes fbcon `rotate_all` = orientation/90 (assumed to match Cog's rotation; check on hardware). The link code on the console is deliberate, like the display page; never logged.
- `internal/update/` – weekly system update trigger: `Due` (settings day/time in the settings timezone, 10 min window, clock after 2026, not within 20 h of the last start or `/data/update/last.json`); starts `d-lite-update.service`. `Last` reads the result for the management portal. The work is in the image (`edge/image/AGENTS.md`, "Updates").
- `internal/manage/` – management portal on `:80`, LAN source addresses only. First visit sets the admin password (SHA-512 crypt in `/data/admin/password-hash`, applied to the `admin` account by `d-lite-admin-password.service`). Weekly update settings (on/off, day, time; default time stored as "") and the last result. SSH section: "Allow SSH login" (off writes `/data/ssh/disabled` and runs `systemctl stop ssh.service`; on removes it and starts it) and keys: edits `/data/ssh/authorized_keys` (the file the setup portal writes; sshd reads it), asks for the admin password again, validates with `internal/sshkeys` (copy of the portal's package), empty removes the file. Session cookie, CSRF token, login rate limit. Never shows the link code or display URL.
- `internal/passwd/` – SHA-512 crypt (`$6$`), checked against glibc on the Pi. Copied in `edge/portal`; keep in sync.
- `internal/status/` – localhost pages for the display: setup instructions (setup pending), link code, waiting / no connection. `/state.json`, `/online.json` (HEAD dakboard.com, cached 3 s).
- `internal/sysinfo/` – IPs, Wi-Fi dBm, board model, monitor name from EDID, timezone, `Meminfo`, MAC suffix.
- `internal/atomicfile/`, `internal/backoff/` – helpers.
- `deploy/d-lite-agent.service` – starts at boot (`WantedBy=multi-user.target`).

## Lifecycle
- Boot: status page and browser start at once. Until `/data/provisioning/complete` exists the display shows setup instructions (setup portal owns port 80). Then: settings reloaded, timezone applied, management portal on `:80`, linking starts.
- No identity: new code, poll every 5 s, new code after 15 min. Linked: check in at start, then every hour. `unassigned` or 401: clear identity, relink. Network errors keep the identity.
- Check-in `config`: `timezone`, `private_url`, `screen_orientation`, `resolution` (`auto` or `WxH`), `schedules`.

## Browser supervision
- Linked and DAKboard reachable: Cog opens the display URL directly. Otherwise the local page, polled every 5 s; when DAKboard becomes available, Cog is restarted on it. Never navigate from the local page to DAKboard in one run: WebKit keeps the old web process (~45 MB).
- Waits up to 5 s for the linker to load the identity at start, so a linked device does not flash the local page.
- Restarts on: exit (backoff 2 s to 1 min), local midnight (settings timezone), orientation / mode / timezone change, link lost or URL changed, mode list changed, MemAvailable < 80 MB or swap (zram) < 25 % free, after 10 min. MemAvailable does not count swap, so with zram it falls late; the swap rule catches that. Thresholds not yet re-measured with zram.
- Cog flags: `--platform=drm -O renderer=gles,rotation=N --webprocess-failure=restart --enable-page-cache=false --bg-color=black`. Env: `WEBKIT_SKIA_MSAA_SAMPLE_COUNT=0`, `TZ`, `COG_PLATFORM_DRM_VIDEO_MODE` (when not auto), `HOME`/`XDG_*` under `/run/d-lite/browser` (wiped before each start). As root, the launcher mounts a 32 MB tmpfs on `cache/` (`XDG_CACHE_HOME`): WebKit's disk cache would otherwise grow to its own limit (100 MB with little free space), all in RAM; a failed mount is logged and Cog starts without the limit. Unverified: how WebKit behaves when that tmpfs is full (expected: stops caching). Never set `WEBKIT_SKIA_ENABLE_CPU_RENDERING=0` (GPU painting hangs the Pi).
- Screen schedule off: CEC standby (best effort; `cec-ctl` exits 0 even when the display does not answer), Cog stopped, `fb0/blank` = 1 (DPMS off). On: unblank, start Cog, CEC image-view-on. Checked every 30 s and on settings change.
- Unit must not set `ProtectKernelTunables` or `RestrictSUIDSGID`: both break WebKit's bubblewrap sandbox (`readPIDFromPeer: Unexpected short read`).

## Flags
`-data-dir /data`, `-base-url https://dakboard.com`, `-status-listen 127.0.0.1:8090` (loopback enforced), `-manage-listen :80` (empty disables), `-iface wlan0`, `-checkin-interval 1h`, `-browser` (default true), `-cog cog`, `-browser-user d-lite-display`, `-browser-dir /run/d-lite/browser`, `-sys-drm /sys/class/drm`, `-cec /dev/cec0`, `-fb-blank /sys/class/graphics/fb0/blank`, `-console-issue /run/d-lite/issue` (empty disables), `-fbcon-rotate /sys/class/graphics/fbcon/rotate_all`, `-version`.

## Measured (test Pi, portrait 1080x1920, DAKboard big-calendar layout)
Steady state about 6 % CPU, MemAvailable 125–150 MB with Cog on DAKboard. Screen off: about 290 MB free.

## Rules
- Never log link codes, serial, id, display URL or passwords. The status page and `/state.json` expose the code: localhost only. The management portal never shows code or URL.
- TLS always verified (system trust store). Never add an insecure option.
- User agent `d-lite-agent/<version>`; do not imitate DAK OS or a browser.
