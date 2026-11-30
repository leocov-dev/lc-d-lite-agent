# Management server

Device registry, pairing codes, MQTT broker, image hosting, and admin interface.

So far: device pairing and registration, device config, heartbeats and events, plus a small admin API for pairing codes and devices.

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
docker run -p 8080:8080 -v lcdcr-data:/data \
  -e ADMIN_TOKEN=change-me -e PAIRING_SECRET=change-me \
  -e PUBLIC_BASE_URL=https://kiosk.example.com -e TRUST_PROXY=true \
  ghcr.io/leocov-dev/lc-display-cast-relay-server
```

## Test

```sh
npm test                               # SQLite
npm run pg:up && npm run test:pg       # SQLite and PostgreSQL (uses ../../localdev)
npm run pg:down
```

[AGENTS.md](AGENTS.md)
