# LC Display Cast Relay

Low-cost HDMI kiosk on a Raspberry Pi Zero W. It shows full-screen 1920×1080 PNG images pushed from a remote management server. The server captures websites (via a headless browser) and relays them to the kiosks as images.

**Status:** Early development. The protocol and the server's device pairing API exist; the kiosk software does not yet.

The full plan is in [.plan/raspberry_pi_zero_w_kiosk_project_plan.md](.plan/raspberry_pi_zero_w_kiosk_project_plan.md).

## Folders

- [edge](edge/): software for the kiosk device
- [backend](backend/): management server and website capture
- [protocol](protocol/): shared API and MQTT schemas
- [localdev](localdev/): Docker Compose stack for local development

[AGENTS.md](AGENTS.md)
