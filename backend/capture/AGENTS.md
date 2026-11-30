# Capture worker (agent notes)

Human overview: [README.md](README.md). Project-wide rules: [../../AGENTS.md](../../AGENTS.md).

Scope: server-side browser automation. Turns website connections into PNGs.

## Responsibilities
- One isolated persistent Chromium profile per website connection (Playwright persistent context). Never share profiles or cookies.
- Remote interactive browser view so an admin can log in, complete MFA, and configure the page.
- Capture at 1920x1080 (default full viewport), after a configurable ready condition or delay.
- Optional prep steps (select dashboard, apply filters).
- Compute SHA-256, record timestamp, version, status, errors.
- Scheduled and manual refresh.
- Detect login pages or auth failures, mark connection as needing attention.

## Rules
- Profiles are credentials. Restrict access, encrypt where practical, protect backups, support deletion/revocation.
- Never expose cookies or tokens to kiosks or logs.
- Do not bypass access controls or anti-bot protections. MFA is completed interactively.
- `sessionStorage` does not persist automatically. Handle separately.
- Enforce concurrency limits. Chromium is heavy and must not affect device messaging.

## Notes
- Output is a snapshot. Kiosks are not interactive under the current design.
- Server workstreams A and B of the plan.
