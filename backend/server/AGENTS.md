# Management server (agent notes)

Human overview: [README.md](README.md). Project-wide rules: [../../AGENTS.md](../../AGENTS.md).

Language: TypeScript / Node with NestJS.

## Stack (as built)
- Node >= 24 (repo `mise.toml` pins 24). TypeScript 7 (`tsc` emits decorator metadata). NestJS 12, ESM only: relative imports need `.js`.
- DB: SQLite (better-sqlite3) or PostgreSQL (pg), picked by `DB_DRIVER`. Kysely for queries and migrations, one code path for both.
- Portable schema rules: `text` and `integer` columns only. Timestamps are ISO-8601 UTC strings with ms (sortable as text). JSON in `text`. Migrations in `src/db/migrations.ts`, in code, never edited once shipped. Kysely 0.29 migration API is in `kysely/migration`.
- Request validation uses the protocol JSON Schemas directly (`src/protocol/schema-validator.ts`, default dir `../../protocol/schemas`, override `PROTOCOL_SCHEMAS_DIR`). No DTO classes.
- Errors: throw `ApiError(status, code, message)`. `ApiErrorFilter` renders every error in the protocol error shape and never echoes request bodies.
- Tests: `node:test` + supertest on compiled output (`npm test`). Same suite runs on PostgreSQL when `TEST_POSTGRES_URL` is set (`npm run pg:up`, `npm run test:pg`). Postgres comes from the repo `localdev/` stack (127.0.0.1:55433); tests use and wipe database `lcdcr_test`. Tests check responses against protocol schemas and that codes and tokens never reach stdout or stderr.

## Layout
- `src/app.ts` – Nest module, `createApp()` (runs migrations, ensures `default` group). `src/main.ts` – listen.
- `src/config.ts` – env config (below).
- `src/devices/` – register, config, heartbeat, events, device auth guard.
- `src/pairing/` – pairing codes and groups.
- `src/admin/` – interim admin API behind `ADMIN_TOKEN`: `POST /admin/pairing-codes`, `GET /admin/devices`, `GET /admin/devices/:uuid` (status, config, last heartbeat, 20 recent events), `POST /admin/devices/:uuid/revoke`, `DELETE /admin/devices/:uuid` (device, events, live session and retained MQTT state; 204), `POST /admin/devices/:uuid/commands` (`{type, params?, ttl_s?}`, 202), `PATCH /admin/devices/:uuid/config` (any of `device_name`, `heartbeat_interval_s`, `timezone`, `rotation`; bumps `config_version`, publishes retained `metadata`).
- `src/mqtt/` – broker layer. `policy.ts`: topic ACL rules from `protocol/mqtt.md`, shared by every broker. `broker.ts`: `DeviceBroker` interface (`start`, `publish`, `revokeDevice`, `isConnected`) and `BrokerHooks` (`verifyDevice`, `onDeviceMessage`, `onConnection`). `aedes-broker.ts`: embedded Aedes. `mqtt.service.ts`: broker-agnostic glue (auth against token hashes, inbound status/heartbeat/events validated against protocol schemas, outbound commands and metadata).
- `src/common/` – `ApiError`, `Clock` (injectable, tests advance it), `RateLimiter`, credential helpers.

## Env
`PORT` (8080), `PUBLIC_BASE_URL`, `MQTT_PUBLIC_URL`, `DB_DRIVER` (sqlite|postgres), `SQLITE_PATH`, `DATABASE_URL`, `PAIRING_SECRET` (required in production), `ADMIN_TOKEN` (admin API off if unset), `PAIRING_CODE_TTL_MINUTES` (15-30, default 30), `REGISTER_LIMIT_PER_IP` (20), `REGISTER_LIMIT_PER_DEVICE` (10), `DEFAULT_HEARTBEAT_INTERVAL_S` (60), `TLS_CERT_FILE` + `TLS_KEY_FILE` (optional direct HTTPS, dev/testing only), `TRUST_PROXY`, `MQTT_BROKER` (embedded|none, default embedded), `MQTT_HOST` (0.0.0.0), `MQTT_PORT` (1883), `MQTT_TLS_CERT_FILE` + `MQTT_TLS_KEY_FILE` (optional direct mqtts on the broker listener; normally a proxy terminates TLS).

Production TLS is terminated by a reverse proxy in front of the server; set `TRUST_PROXY`. See plan §7 "TLS termination".

## Docker
- `Dockerfile` here, build context is the repo root (copies `protocol/schemas`; `.dockerignore` at the root whitelists only what the image needs). Both stages run on the target platform: `better-sqlite3` has no prebuilt for this Node ABI and compiles (python3, make, g++ in the build stage only).
- Image env defaults: `NODE_ENV=production`, `SQLITE_PATH=/data/lcdcr.sqlite`, `PROTOCOL_SCHEMAS_DIR=/app/protocol/schemas`. Runs as `node`; healthcheck hits `/api/v1/health`.
- CI: `.github/workflows/server-image.yml` pushes `ghcr.io/leocov-dev/lc-display-cast-relay-server` (`latest`, `sha-<short>`) for amd64 + arm64 on pushes to `main` touching the server or schemas. The repo is private; the package is set public by hand on GitHub so hosts pull without credentials.
- MQTT behind a proxy: a TCP TLS proxy on 8883 terminates TLS (e.g. Traefik TCP router with `HostSNI`) and forwards plain TCP to 1883. Set the proxy's idle/read timeout well above the 60 s keep-alive; Traefik v3 entrypoints default `readTimeout` to 60 s, which drops idle sessions.
- Environment-specific deployment notes (hosts, test servers) live in the untracked `.agent/local.md`, not here.

## MQTT (as built)
- Embedded Aedes 1.x, in-memory persistence. On startup: all devices marked offline (no session survives a restart), then retained `metadata` republished from the DB for every unrevoked device. Devices fetch `GET /devices/config` after each connect anyway.
- Auth: client ID and username must both be the device UUID; password is the device token, checked against the stored hash; revoked tokens fail. Re-register and revoke drop the live session.
- ACLs: exact topics only. Denied subscribe returns SUBACK 0x80 and keeps the connection. Denied publish closes the connection (MQTT 3.1.1 has no publish NACK). Device payloads capped at 16 KiB.
- Online/offline: from broker connect/disconnect, plus `status` messages and the last will. A late `offline` will is ignored while the device has a live session. Writes per device go through one queue so they apply in order. `online`, `status_changed_at` columns on `devices`.
- Invalid device payloads are dropped with a warning naming the schema path, never the values.
- Commands are not stored server-side. Acks arrive as `command_ack` events.
- Node: run tests through `mise exec --` (or an activated mise shell). A shell on another Node major segfaults loading `better-sqlite3`.

## Credentials
- Pairing codes: 8 Crockford base32 chars, stored as HMAC-SHA256 keyed by `PAIRING_SECRET` (low entropy, so not a plain hash). Claimed with a conditional update inside the register transaction.
- Device tokens: `dt_` + 256 random bits, stored as SHA-256. Re-registering a UUID replaces the hash, which revokes the old token. Admin revoke sets `revoked_at` (auth then returns `device_revoked`).
- Rate limit is in memory, per process. Needs a shared store before running more than one replica.

## Decisions
- Broker is pluggable: external Mosquitto, or embedded Node broker in the same process/container for dev and small deployments. Keep one broker abstraction, one auth model, same topics.
- Self-hosted Docker first. Provide Docker Compose and Kubernetes examples. Capture worker deploys as a separate container.
- Admin UI: Vue + Quasar SPA. Built to static files and served by NestJS. Single container is a requirement for small deployments. Keep the API UI-agnostic.
- Embedded broker: Aedes. Auth via its `authenticate`, `authorizePublish`, `authorizeSubscribe` hooks backed by the device token store. No MQTT 5, clustering needs Redis or Mongo. Neither matters for v1.
- Broker interface: `verifyDevice`, publish/subscribe authorization, `revokeDevice`. Aedes built (see "MQTT (as built)").
- Mosquitto path: use the dynamic security plugin, managed from NestJS. Do not use mosquitto-go-auth (archived). Spike before promising parity, and check the plugin's default ACL behavior.
- Admin UI needs a live remote browser view for capture login (noVNC or CDP screencast). Framework-independent.

Scope: authority for devices, configuration, commands, and content.

## Responsibilities
- Device registry, config, status, content, commands.
- Pairing codes: store hash, single-use, 15-30 min expiry, bound to account/group, rate-limited.
- Issue individually revocable device tokens (decided: tokens, not client certs). Store only token hashes.
- MQTT broker integration. Retain latest desired config and content version so reconnecting devices fetch current state.
- Serve images over HTTPS.
- Admin interface including website connections and assignments.

## Suggested REST
- `POST /api/v1/devices/register`
- `POST /api/v1/devices/heartbeat`
- `GET /api/v1/devices/config`
- `GET /api/v1/images/{id}`
- `POST /api/v1/devices/events`

These are illustrative. Define real schemas in `../../protocol/`.

## Rules
- Website connections are separate records from kiosks. One connection can serve many kiosks.
- Keep last good image so a failed capture does not blank kiosks.
- Isolate capture workers from the device API and broker.
- Never log pairing codes or credentials.
