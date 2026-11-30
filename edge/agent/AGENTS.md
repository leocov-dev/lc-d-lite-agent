# Device agent (agent notes)

Human overview: [README.md](README.md). Project-wide rules: [../../AGENTS.md](../../AGENTS.md). Protocol: `../../protocol/mqtt.md`, `../../protocol/rest.md`. Phases 4 and 5 of the plan.

Scope: device manager and (Phase 5) image manager in one Go process.

## Stack
- Go, pinned in repo `mise.toml`. Module `lcdcr/edge/agent`. `make build-arm`: static `CGO_ENABLED=0 GOARCH=arm GOARM=6` binary (~7.7 MB). No cgo without asking the owner.
- One dependency: `github.com/eclipse/paho.mqtt.golang` (MQTT 3.1.1). Everything else stdlib: `crypto/tls` and `net/http` with the OS trust store.
- `internal/atomicfile` and `internal/uuid` are copies of the portal's packages; keep them in sync (or merge the edge modules later).

## Layout
- `cmd/agent/` – flags, slog, signals.
- `internal/agent/` – the loop. One goroutine owns state; MQTT connect and the reboot flush run in helpers reporting over channels. `Conn` interface: paho in production, a fake in `agent_test.go`. `e2e_test.go` (build tag `e2e`) runs against a real server via `scripts/e2e.sh`.
- `internal/mqttconn/` – paho adapter, broker URL parsing. Paho auto-reconnect is off; the agent drives reconnects.
- `internal/api/` – REST client (`GET /devices/config`, heartbeat and event fallbacks).
- `internal/identity/` – reads the portal's files, keeps `agent/config.json`.
- `internal/command/` – command rules (expiry, dedupe, unknown → rejected).
- `internal/backoff/`, `internal/sysinfo/`.
- `deploy/kiosk-agent.service` + `deploy/kiosk-agent.path` – installed by `edge/image` (`stage-kiosk/05-agent`); only the path unit is enabled.

## Flags
`-data-dir /data`, `-reboot-command "systemctl reboot"`, `-time-wait 90s` (NTP wait before the first TLS connection), `-version`.

## Files under `-data-dir`
- Reads `device.json` and `identity/device_token` (written by the portal). Never logs the token.
- Writes `agent/config.json` (last applied config, atomic) only when the config changes.
- `reregister` removes `provisioning/complete`, `identity/device_token` and `agent/config.json`, then reboots. Keeps `identity/device_uuid`, `device.json` and the Wi-Fi profile. Next boot: portal starts (its unit needs the marker absent), agent does not.

## Behaviour
- Connect: client ID and username from `device.json`, password = token, clean session off, keep-alive 60 s, retained last will `{"state":"offline"}`. Subscribe to `commands`, `image/available`, `metadata`; publish retained `status` online; flush queued events; `GET /devices/config`.
- Reconnect: backoff 1 s → 5 min, ×0.8–1.2 jitter, forever. Broker or server outages never touch Wi-Fi or commissioning state.
- Config: the server is authoritative; any difference is applied, saved and reported with `config_applied`. A retained `metadata` with a newer `config_version` triggers a fetch.
- Heartbeat every `heartbeat_interval_s` (first after 5 s). MQTT down: `POST /devices/heartbeat`, then queued events over REST. Outbox holds 32 events.
- Commands: expired or malformed ignored; redeliveries ignored (last 64 IDs); unknown type → `rejected`. `identify` → `rejected` until the renderer exists. `restart` → accepted, completed, reboot after the acks are delivered (≤ 5 s). `refresh` → re-fetch config (Phase 5: image too).
- SIGTERM: retained `status` offline, then clean disconnect.

## Unit
`kiosk-agent.path` (`PathExists=/data/provisioning/complete`) starts the service at boot and right after commissioning; the portal exits without a reboot, and a boot-time condition alone missed that (seen on hardware: the agent waited for `time-sync.target`, checked the marker a second before the portal wrote it, and never ran). To stop the agent for maintenance, stop the path unit too: `systemctl stop kiosk-agent.path kiosk-agent`. Service: `After=network-online.target time-sync.target`, `ConditionPathExists=/data/provisioning/complete`, `Restart=always`, no start limit. No dependency on the portal. Runs as root (writes `/data`, reboots) with `ProtectSystem=strict`, `ReadWritePaths=/data`, `NoNewPrivileges`.

## Status
- Unit tests (fake broker, `-race`) and e2e against the local server (embedded Aedes) pass.
- Zero 2 W, 2026-11-30, run by hand from `/tmp` against a real TLS proxy deployment: connects in under 0.5 s, heartbeat fields filled (memory, CPU temp, Wi-Fi RSSI, time sync), config change applied and saved, refresh/identify/restart acked, offline on SIGTERM, no token in the log.
- Built prod image, Zero 2 W, 2026-11-30: service under `ProtectSystem=strict` connects over TLS; real `restart` acked, rebooted, back online in ~65 s with the agent started at boot. Path unit (post-commissioning start) and `reregister` on hardware still to test.
