# Provisioning portal (agent notes)

Human overview: [README.md](README.md). Project-wide rules: [../../AGENTS.md](../../AGENTS.md).

Scope: first-boot and recovery commissioning service. Separate from the display and registration services.

**Rework pending (dak-os-lite):** Wi-Fi, NM, state, timesync, sshkeys, captive DNS and the web shell stay. `internal/register` and the server URL / pairing code / device-name form fields target the deleted backend and will be replaced by DAKboard registration (see `.plan/dak-os-lite.md`). Sections below that mention the server, token or `device.json` describe the old behavior until then.

## Status
- Milestone A (exclusive AP-only mode): built. Unit tests pass; end-to-end against the real server works on a Mac with `-dev-fake-network`. Hardware test 2026-11-28 on the Zero 2 W: iPhone joined `Kiosk-Setup-E236`, submitted form (HomeNet, open; server over http on the Mac LAN), registered in ~7 s (Wi-Fi join 6.4 s), `kiosk-wifi` promoted, AP and captive conf removed, portal exited 0, no secrets in journal. Reboot afterwards: came up on `kiosk-wifi`, marker kept, no AP or captive conf left, rerun exits "already complete". Not yet tested: WPA password network, wrong password, HTTPS.
- Concurrent AP + client mode: decided not to implement for now (see plan §4).

## Stack
- Go, pinned in repo `mise.toml`. Stdlib only. `make build-arm` gives a static `CGO_ENABLED=0 GOARCH=arm GOARM=6` binary (~9 MB).
- Module `lcdcr/edge/portal`.

## Layout
- `cmd/portal/` – flags, startup, captive DNS file, signal handling.
- `internal/state/` – `/data` files, UUID, registration save, completion marker.
- `internal/atomicfile/` – temp file, fsync, rename, fsync dir.
- `internal/nm/` – `WiFi` interface. `NMCLI` (real) and `Fake` (tests, dev). Keyfile rendering, scan parsing, connect-error classification.
- `internal/timesync/` – `timedatectl show -p NTPSynchronized` poll.
- `internal/register/` – probe + `POST /api/v1/devices/register`, `APIError`, `NetError` kinds (DNS, refused, timeout, clock, cert untrusted/expired/name, not TLS).
- `internal/flow/` – commissioning state machine and installer-facing messages.
- `internal/web/` – HTTP handler, scan cache, `templates/page.html` (embedded).
- `deploy/kiosk-portal.service` – systemd unit.

## Flags
`-listen :80`, `-data-dir /data`, `-iface wlan0`, `-nm-keyfile-dir /etc/NetworkManager/system-connections`, `-dnsmasq-dir /etc/NetworkManager/dnsmasq-shared.d`, `-hardware-model` (auto from `/proc/device-tree/model`), `-force` (run although complete; recommissioning), `-dev-fake-network` (dev only), `-version`.

## Files
Under `-data-dir`:
- `identity/device_uuid` – created on first run, never rewritten. Malformed file is a fatal error, not a regenerate.
- `identity/device_token` – 0600.
- `ssh/authorized_keys` – owner's public keys from the optional "SSH public key" form field (`internal/sshkeys`: plain keys only, no options, max 20). 0644 root. Written only when the field is non-empty, so recommissioning with it empty keeps existing keys. The image's sshd reads it for user `admin`; host keys live next to it (made by the image, not the portal).
- `device.json` – name, `api_base_url`, `mqtt`, `config`, `server_time`, `registered_at`. No secrets.
- `provisioning/complete` – written last. Portal exits 0 at start if present (unless `-force`); unit also has `ConditionPathExists=!`.

Wi-Fi password lives only in the NM keyfile (`kiosk-wifi-<rand>.nmconnection`, 0600), loaded with `nmcli connection load`. Never on a command line, never netplan.

Captive DNS: `kiosk-captive.conf` (`address=/#/10.42.0.1`) in `-dnsmasq-dir`, written at start, removed on clean exit.

## NM connections
`kiosk-setup` (AP, open, shared, 10.42.0.1/24, band bg), `kiosk-wifi-new` (candidate, autoconnect off), `kiosk-wifi` (promoted, autoconnect on, priority 10). Other profiles on the device are left alone.

## Flow (exclusive mode)
Submit → validate form (nothing touched on error) → AP down → load + activate candidate (30 s) → wait NTP 60 s (https URLs only) → probe server (an `http://` URL that the server redirects to `https://` on the same host is upgraded, NTP wait runs, probe again; other redirects fail with "Server redirects to …") → register → save token + device.json → promote candidate → mark complete → delete AP → exit 0.
Any failure: delete candidate, AP back up, error shown on next page load. Old `kiosk-wifi` and files untouched (token written only after 201).
TLS "not yet valid" maps to a clock message, not a pairing error.
After a failure the form is refilled from memory (name, SSID, server, SSH keys; pairing code too unless the error was a `pairing_code_*` one). Credentials that actually joined the Wi-Fi are kept in memory, and an empty password field for that same SSID reuses them, so a pairing/server failure does not mean retyping the Wi-Fi password. Memory only, gone when the portal exits; a password that failed to join is never kept.

## Form
- Startup: `Scanner.Initial` scans (up to 3 tries, 2 s apart, while empty). Until it finishes the page is a "Searching for Wi-Fi networks" screen that refreshes every 2 s.
- Network: `<select name=ssid>` of scanned networks (strongest first, unsupported security disabled) plus "Other network…" (`__other__`), which uses the `ssid_other` text box (hidden SSIDs, out of range). No scan results: just the text box. Works without JS; the inline script only hides the text box unless "Other" is chosen and updates the saved-password hint. Not a `<datalist>`: captive-sheet web views handle it badly.
- Pairing code: dash optional. `flow.NormalizePairingCode` uppercases, drops spaces/dashes, and sends `XXXX-XXXX`; the script also formats as you type.

## Rules
- Active during setup and recovery only. Never exposed on the normal network.
- Must work even if the display app crashes. No dependency on agent or renderer.
- Never log pairing codes, tokens, Wi-Fi passwords, or request bodies. Tests assert this (`flow_test.go`).
- Server address accepts `https://` or `http://`; a bare host gets `https://`. Production TLS is terminated by the server's reverse proxy; the portal uses the OS trust store. The NTP wait before registering applies to `https://` only.

## Testing on the Pi
1. `make deploy` (installs binary + unit; does not enable).
2. On the serial console: `sudo mkdir -p /data && sudo kiosk-portal` (add `-force` to rerun after success).
3. Phone joins `Kiosk-Setup-XXXX`; portal sheet should open.
4. Registration needs a server. The old backend is gone from this branch (see `main` history); until DAKboard registration lands, the registration step cannot complete end to end.
5. Undo: `sudo rm -rf /data/identity /data/device.json /data/provisioning; nmcli con delete kiosk-wifi`.
