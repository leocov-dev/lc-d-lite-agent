# LC Display Cast Relay: DAK OS Lite

A lightweight, read-only Raspberry Pi image for showing a [DAKboard](https://dakboard.com) display on low-power, low-memory devices like the Pi Zero 2 W. It replaces DAKboard's DAK OS and works with the DAKboard website.

- Set up Wi-Fi from your phone through a captive portal (no IP address to look up).
- Registers with DAKboard so it appears in your account.
- Runs a minimal browser on a read-only system.

**Status:** Early development on branch `feature/dak-os-lite`. The Wi-Fi setup portal and image build work. The browser display and DAKboard registration are not built yet.

Plan: [.plan/dak-os-lite.md](.plan/dak-os-lite.md)

## Folders

- [edge](edge/): everything that runs on the device

[AGENTS.md](AGENTS.md)
