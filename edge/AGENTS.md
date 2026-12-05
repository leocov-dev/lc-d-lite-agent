# Edge (agent notes)

Human overview: [README.md](README.md). Project-wide rules: [../AGENTS.md](../AGENTS.md).

Everything that runs on the Pi Zero 2 W. Constraints apply to all units: 512 MB RAM, single 2.4 GHz Wi-Fi radio, weak CPU, SD card wear.

## Units
- `image/`: builds the OS image that bundles the other units.
- `portal/`: Go. Commissioning and recovery. Must stay independent of the display. Registration code inside targets the deleted backend and is being replaced (see its AGENTS.md).
- `agent/`: Go, `d-lite-agent`. DAKboard link and check-in, local link-code page. Browser supervision and management portal will be added here (one process).

## Rules
- Performance first: measure RAM and CPU before adding anything to the image.
- Minimize SD writes. Runtime data in RAM.
- No website credentials or cookies persisted on the device beyond what DAKboard registration needs.
