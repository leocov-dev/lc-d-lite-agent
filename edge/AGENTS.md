# Edge (agent notes)

Human overview: [README.md](README.md). Project-wide rules: [../AGENTS.md](../AGENTS.md).

Everything that runs on the Zero W. Constraints apply to all units here: 512 MB RAM, single 2.4 GHz Wi-Fi radio, weak CPU, SD card wear.

## Units
- `image/`: builds the OS image that bundles the other units.
- `portal/`: Go. Commissioning and recovery. Must stay independent of `agent/` and `renderer/`.
- `agent/`: server communication and image download.
- `renderer/`: HDMI output.

## Rules
- Kiosk is a display appliance. No browser, no website credentials or cookies.
- Minimize SD writes. Runtime data in RAM.
- Shared message schemas live in `../protocol/`. Do not duplicate them here.
