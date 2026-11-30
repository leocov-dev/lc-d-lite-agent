# Display renderer (agent notes)

Human overview: [README.md](README.md). Project-wide rules: [../../AGENTS.md](../../AGENTS.md).

Scope: Go HDMI output (DRM/KMS). No cgo: ioctls via `golang.org/x/sys/unix`. Separate process so failures are isolated.

## Responsibilities
- Decode PNG with Go `image/png` (whole image in memory is fine), convert to XRGB8888 (Spikes 2+3).
- Render into back buffer, switch only after successful decode.
- Show placeholder until first image arrives.
- Keep last good image on screen if a new one fails.

## Notes
- Decided: DRM/KMS, two dumb buffers, page flips (Spikes 2+3). The spike was C++/libpng; re-measure with Go.
- Budget: 1920x1080 RGB565 ~3.96 MiB, RGB888 ~5.93 MiB, double RGB565 ~7.91 MiB.
- Measure decode time and update latency on real hardware.
- Interface to agent (IPC, shared memory, or in-process library) not decided.
- Phase 5 of the plan.
