# Display renderer (agent notes)

Human overview: [README.md](README.md). Project-wide rules: [../../AGENTS.md](../../AGENTS.md).

Scope: C++ HDMI output. Separate process so failures are isolated.

## Responsibilities
- Decode PNG with libpng, convert to display pixel format (RGB565 or RGB888).
- Render into back buffer, switch only after successful decode.
- Show placeholder until first image arrives.
- Keep last good image on screen if a new one fails.

## Notes
- Open: framebuffer vs DRM/KMS on the chosen OS release. Validate early on Zero W.
- Budget: 1920x1080 RGB565 ~3.96 MiB, RGB888 ~5.93 MiB, double RGB565 ~7.91 MiB.
- Measure decode time and update latency on real hardware.
- Interface to agent (IPC, shared memory, or in-process library) not decided.
- Phase 5 of the plan.
