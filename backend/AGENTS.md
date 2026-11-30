# Backend (agent notes)

Human overview: [README.md](README.md). Project-wide rules: [../AGENTS.md](../AGENTS.md).

Everything that runs off-device. Authority for devices, config, commands, and content.

## Units
- `server/`: registry, pairing, MQTT broker integration, image hosting, admin UI.
- `capture/`: Chromium/Playwright workers that produce PNGs from website connections.

## Deployment
- Self-hosted, container-based. Each unit ships as its own image. Examples for Docker Compose and Kubernetes.
- Persistent state (DB, images, browser profiles) must live on mounted volumes.

## Rules
- Isolate `capture/` from the device API and MQTT broker. A slow or crashed browser must not interrupt device communications.
- Website connections are separate from kiosk records.
- Browser profiles are credentials. Never expose to kiosks or logs.
- Shared message schemas live in `../protocol/`. Do not duplicate them here.
