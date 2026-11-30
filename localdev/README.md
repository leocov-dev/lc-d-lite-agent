# Local dev

Docker Compose stack for services needed during development.

| Service | Address | Login |
|---|---|---|
| PostgreSQL 17 | `127.0.0.1:55433` | `lcdcr` / `lcdcr`, databases `lcdcr` (dev) and `lcdcr_test` (tests) |

```sh
docker compose -f localdev/compose.yml up -d --wait   # start
docker compose -f localdev/compose.yml down           # stop, keep data
docker compose -f localdev/compose.yml down -v        # stop, delete data
```

Run the server against it:

```sh
DB_DRIVER=postgres DATABASE_URL=postgres://lcdcr:lcdcr@127.0.0.1:55433/lcdcr npm run dev
```

[AGENTS.md](AGENTS.md)
