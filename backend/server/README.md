# Management server

Device registry, pairing codes, MQTT broker, image hosting, and admin interface.

So far: device pairing and registration, device config, heartbeats and events, an embedded MQTT broker (status, heartbeats, commands, config changes), plus a small admin API for pairing codes and devices.

## Run

Needs Node 24 or newer.

```sh
npm install
ADMIN_TOKEN=change-me PAIRING_SECRET=change-me npm run dev
```

Data goes to `data/lcdcr.sqlite` by default. For PostgreSQL set `DB_DRIVER=postgres` and `DATABASE_URL`; a local one is in [localdev](../../localdev/).

Create a pairing code:

```sh
curl -X POST -H "Authorization: Bearer change-me" http://localhost:8080/api/v1/admin/pairing-codes
```

## Docker

Image: `ghcr.io/leocov-dev/lc-display-cast-relay-server` (built by GitHub Actions on pushes to `main`). Data lives in `/data`.

```sh
docker run -p 8080:8080 -p 1883:1883 -v lcdcr-data:/data \
  -e ADMIN_TOKEN=change-me -e PAIRING_SECRET=change-me \
  -e PUBLIC_BASE_URL=https://kiosk.example.com -e TRUST_PROXY=true \
  -e MQTT_PUBLIC_URL=mqtts://kiosk.example.com:8883 \
  ghcr.io/leocov-dev/lc-display-cast-relay-server
```

Port 8080 is HTTP, 1883 is MQTT. Put TLS in front of both: a reverse proxy for HTTPS, and a TLS TCP proxy from 8883 to 1883 for MQTT.

## Test

```sh
npm test                               # SQLite
npm run pg:up && npm run test:pg       # SQLite and PostgreSQL (uses ../../localdev)
npm run pg:down
```

[AGENTS.md](AGENTS.md)
