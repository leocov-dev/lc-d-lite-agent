# Spikes

Throwaway experiments run on real hardware. Results are recorded in [.plan/zero-w-spike-results.md](../../.plan/zero-w-spike-results.md).

- `01-baseline/` – device inventory (`ssh dev@<pi> 'sh -s' < 01-baseline/run.sh`)
- `02-display/` – DRM/KMS vs fbdev, PNG decode and render cost (`./build.sh`, then copy `out/disp` and `out/corpus` to the Pi; read-only)
- `05-ap/` – setup access point, captive DNS, AP/client switching (changes the system; run over serial, `ap.sh undo` reverts)
- `06-readonly/` – read-only overlay root plus writable `/data` (needs reboots; run over serial or SSH, `ro.sh undo` reverts)
- `07-time/` – clock, NTP, and TLS without an RTC (changes the clock and firewall; `run.sh undo` reverts)
- `08-toolchain/` – ARMv6 cross-compile toolchain in Docker (`08-toolchain/build.sh`)
