# Local dev (agent notes)

Human overview: [README.md](README.md). Project-wide rules: [../AGENTS.md](../AGENTS.md).

- One Compose file, `compose.yml`, for every local dev dependency. Add new services here, not per package.
- Compose project name is `lcdcr-localdev`. Keep it explicit: another unrelated `localdev` stack runs on this machine (container `localdev-postgres-1`, port 55432).
- Bind ports to `127.0.0.1` only. Use the 554xx range to avoid clashing with default ports.
- Dev credentials here are fixed and local-only. Never reuse them anywhere else.
- `postgres/init/*.sql` runs only when the volume is first created. After changing it: `down -v`, then `up`.
- `lcdcr_test` is dropped and recreated (`drop schema public cascade`) by `backend/server` tests. Never point tests at `lcdcr`.
- Server scripts using this stack: `npm run pg:up`, `npm run test:pg`, `npm run pg:down` in `backend/server`.
