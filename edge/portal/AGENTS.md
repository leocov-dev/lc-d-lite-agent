# Provisioning portal (agent notes)

Human overview: [README.md](README.md). Project-wide rules: [../../AGENTS.md](../../AGENTS.md).

Scope: first-boot and recovery Wi-Fi setup. Separate from the display (`d-lite-agent`) so a browser crash cannot block recovery.

DAKboard linking is not part of setup: after the marker is written, `d-lite-agent` shows a link code on the display.

## Status
- Exclusive AP-only mode: built and hardware-tested 2026-11-28 on the Zero 2 W with the old registration flow (join, promote, AP and captive conf removed, reboot comes up on `d-lite-wifi`). Not yet tested: WPA password network, wrong password.
- D-Lite rework (2026-12-05): server registration, pairing code, device name, NTP wait and device UUID removed; timezone and admin password added (password required since 2026-12-05). Unit-tested; not yet run on hardware.
- Concurrent AP + client mode: not planned (see plan).

## Stack
- Go, pinned in repo `mise.toml`. Stdlib only. `make build-arm` gives a static `CGO_ENABLED=0 GOARCH=arm GOARM=6` binary (~9 MB).
- Module `lcdcr/edge/portal`.

## Layout
- `cmd/portal/` – flags, startup, captive DNS file, signal handling.
- `internal/state/` – `/data` files: timezone (merged into `d-lite/settings.json`), admin password hash, SSH keys, completion marker.
- `internal/atomicfile/` – temp file, fsync, rename, fsync dir.
- `internal/nm/` – `WiFi` interface. `NMCLI` (real) and `Fake` (tests, dev). Keyfile rendering, scan parsing, connect-error classification.
- `internal/passwd/` – SHA-512 crypt; copy of `edge/agent/internal/passwd`, keep in sync.
- `internal/sshkeys/` – authorized_keys parsing.
- `internal/uuid/` – random names for NM keyfiles.
- `internal/flow/` – commissioning state machine and installer-facing messages.
- `internal/web/` – HTTP handler, scan cache, timezone list (`zone1970.tab`), `templates/page.html` (embedded).
- `deploy/d-lite-portal.service` – systemd unit.

## Flags
`-listen :80`, `-data-dir /data`, `-iface wlan0`, `-nm-keyfile-dir /etc/NetworkManager/system-connections`, `-dnsmasq-dir /etc/NetworkManager/dnsmasq-shared.d`, `-zoneinfo /usr/share/zoneinfo`, `-force` (run although complete; recommissioning), `-dev-fake-network` (dev only), `-version`.

## Files
Under `-data-dir`:
- `d-lite/settings.json` – `timezone` key merged in (other keys kept), 0644. Read by `d-lite-agent`.
- `admin/password-hash` – SHA-512 crypt, 0600, dir 0700. Required form field; applied by `systemctl restart d-lite-admin-password.service`.
- `ssh/authorized_keys` – owner's public keys from the optional "SSH public key" form field (`internal/sshkeys`: plain keys only, no options, max 20). 0644 root. Written only when the field is non-empty, so recommissioning with it empty keeps existing keys. The image's sshd reads it for user `admin`; host keys live next to it (made by the image, not the portal).
- `provisioning/complete` – written last. Portal exits 0 at start if present (unless `-force`); unit also has `ConditionPathExists=!`.

Wi-Fi password lives only in the NM keyfile (`d-lite-wifi-<rand>.nmconnection`, 0600), loaded with `nmcli connection load`. Never on a command line, never netplan.

Captive DNS: `d-lite-captive.conf` (`address=/#/10.42.0.1`) in `-dnsmasq-dir`, written at start, removed on clean exit.

## NM connections
`d-lite-setup` (AP, open, shared, 10.42.0.1/24, band bg), `d-lite-wifi-new` (candidate, autoconnect off), `d-lite-wifi` (promoted, autoconnect on, priority 10). Other profiles on the device are left alone.

## Flow (exclusive mode)
Submit → validate form (nothing touched on error; admin password hashed here) → AP down → load + activate candidate (30 s) → save timezone, admin hash, SSH keys → promote candidate → mark complete → delete AP → `timedatectl set-timezone`, restart `d-lite-admin-password.service` (failures logged only) → exit 0.
Any failure: delete candidate, AP back up, error shown on next page load. Old `d-lite-wifi` untouched.
After a failure the form is refilled from memory (SSID, timezone, SSH keys; never passwords). Credentials that joined the Wi-Fi are kept in memory, and an empty password field for that same SSID reuses them. Memory only, gone when the portal exits; a password that failed to join is never kept.

## Form
- Startup: `Scanner.Initial` scans (up to 3 tries, 2 s apart, while empty). Until it finishes the page is a "Searching for Wi-Fi networks" screen that refreshes every 2 s.
- Network: `<select name=ssid>` of scanned networks (strongest first, unsupported security disabled) plus "Other network…" (`__other__`), which uses the `ssid_other` text box (hidden SSIDs, out of range). No scan results: just the text box. Works without JS; the inline script only hides the text box unless "Other" is chosen and updates the saved-password hint. Not a `<datalist>`: captive-sheet web views handle it badly.
- Timezone: `<select>` from `zone1970.tab`, UTC first; the script preselects the phone's `Intl` timezone. Required admin password with confirm (min 8). Optional SSH keys.
- Done / working pages tell the user to look at the display for the link code.

## Rules
- Active during setup and recovery only. Never exposed on the normal network.
- Must work even if the display app crashes. No dependency on agent or renderer.
- Never log Wi-Fi or admin passwords, or request bodies. Tests assert this (`flow_test.go`).

## Testing on the Pi
1. `make deploy` (installs binary + unit; does not enable).
2. On the serial console: `sudo mkdir -p /data && sudo d-lite-portal` (add `-force` to rerun after success).
3. Phone joins `d-lite-setup-XXXX`; portal sheet should open.
4. After success the display (via `d-lite-agent`) shows the link code.
5. Undo: `sudo rm -rf /data/provisioning; nmcli con delete d-lite-wifi`.
