# Zero W Hardware Spikes

Checks and scripts to run on a real Pi Zero W over SSH. They cover the Phase 0 risk spikes and the Phase 1 groundwork in [phases.md](phases.md). Design context is in [raspberry_pi_zero_w_kiosk_project_plan.md](raspberry_pi_zero_w_kiosk_project_plan.md).

## Ground rules

- Scripts live in `edge/spikes/<nn-name>/`. Each has a `run.sh` that prints plain results, so output can be pasted back or saved.
- Record results in `.plan/zero-w-spike-results.md` (one section per spike: date, OS release, numbers, verdict).
- Spikes are throwaway. Anything worth keeping gets moved into `edge/agent`, `edge/renderer`, `edge/portal`, or `edge/image`.
- Spikes are read-only on the system where possible. Anything that changes config says so at the top of the script and has an undo.
- Run each timing test several times and report min, median, max.

## Prerequisites

- [ ] Raspberry Pi OS Lite 32-bit flashed. Note exact release and kernel in the results file.
- [x] SSH works with key auth.
- [ ] HDMI monitor attached at 1920×1080.
- [ ] Second access path that survives Wi-Fi changes. The Zero W has one radio, so AP-mode tests (spike 5) will drop an SSH session carried over Wi-Fi. Options, in order of preference:
  - [ ] USB gadget Ethernet (`g_ether`) over the micro-USB data port
  - [x] USB serial console (Feather M0 bridge, 115200)
  - [ ] Wired link via USB Ethernet adapter and OTG cable
- [ ] Test machine on the same network (this Mac) for serving test files, running a local MQTT broker, and iperf3.

## Spike 1: Baseline inventory

Goal: know exactly what we are building on.

- [x] Script: collect OS release, kernel, architecture (`armv6l`), CPU info, firmware version
- [x] Free RAM and swap at idle, GPU memory split (`vcgencmd get_mem gpu`)
- [x] Running services and idle CPU/memory (`systemctl list-units`, `top`)
- [x] Idle temperature and throttle flags (`vcgencmd measure_temp`, `get_throttled`)
- [x] Boot time (`systemd-analyze`, `systemd-analyze blame`)
- [x] NetworkManager version and whether it is the default network stack on this release
- [x] Which glibc and libstdc++ versions are installed (affects cross-compiling)

Decides: image baseline, which services to strip, cross-compile target.

## Spike 2: Display path

Goal: choose framebuffer vs DRM/KMS and confirm clean 1920×1080 output.

- [ ] Enumerate what exists: `/dev/fb0`, `/dev/dri/*`, `fbset -i`, `modetest` or `kmsprint`, active overlay in `config.txt` (`vc4-kms-v3d`, `vc4-fkms-v3d`, or legacy)
- [ ] Confirm connected mode and refresh rate. Note whether 1080p60 is stable on mini-HDMI
- [ ] Console off-screen: disable blinking cursor and console on the display
- [ ] Framebuffer test: small C program writes a test pattern to `/dev/fb0` at the active depth
- [ ] DRM/KMS test: small C program using libdrm dumb buffers and a mode set, with a page flip between two buffers
- [ ] Compare pixel formats: RGB565 vs XRGB8888 (memory use, visible banding, copy time)
- [ ] Check tearing and flip behavior when swapping a full 1080p buffer
- [ ] Check behavior on HDMI hot-unplug and replug, and when the monitor is off at boot

Decides: renderer display API, pixel format, whether double buffering is practical.

## Spike 3: PNG decode and render cost

Goal: real numbers for decode time, memory, and CPU on the Zero W.

- [ ] Test corpus (generated on the Mac, checked into `edge/spikes/` or a scratch dir):
  - [ ] Flat-color UI screenshot
  - [ ] Text-heavy dashboard
  - [ ] Chart or graph with gradients
  - [ ] Photo-like or noisy image (worst case)
  - [ ] Record file size of each
- [ ] C++ program with libpng: decode each file, convert to RGB565 and XRGB8888
  - [ ] Wall time per stage (read, decode, convert, copy to display buffer)
  - [ ] Peak RSS (`/usr/bin/time -v` or `getrusage`)
  - [ ] Try streaming/row-by-row decode vs whole-image decode
- [ ] SHA-256 time for each file (`sha256sum`, `openssl speed sha256`, and in-process)
- [ ] CPU temperature and `get_throttled` before and after a sustained loop of 100 decodes
- [ ] Time to put the decoded image on screen end to end

Decides: feasible update interval, whether the renderer must stream decode, buffer format.

## Spike 4: Network throughput and TLS cost

Goal: can the Zero W's 2.4 GHz Wi-Fi and CPU keep up with the image path and MQTT?

**Skipped (2026-11-29):** measured instead with the real agent, broker and server in Phases 4-5.

- [ ] `iperf3` over Wi-Fi in both directions. Record signal strength and channel
- [ ] Serve the PNG corpus over HTTPS from the Mac (local TLS cert). Time `curl` downloads: connect, TLS handshake, transfer, total
- [ ] CPU use during download and TLS decrypt
- [ ] Repeat with a cold connection vs a kept-alive connection
- [ ] MQTT over TLS
  - [ ] Run Mosquitto locally on the Mac
  - [ ] `mosquitto_pub`/`mosquitto_sub` on the Zero W: connect time, round-trip latency
  - [ ] Idle memory of a long-lived MQTT client process
  - [ ] Reconnect time after Wi-Fi drop
- [ ] Evaluate MQTT client library options for Go (`paho.mqtt.golang` chosen for the agent) by binary size and RSS
- [ ] HTTPS client: Go `net/http` (stdlib), measure RSS

Decides: update interval, client libraries, whether TLS session reuse matters.

## Spike 5: NetworkManager AP and recovery

Goal: prove the commissioning network flow on the onboard radio. Do this over the second access path from the prerequisites.

- [x] Confirm `nmcli` can create an open or WPA2 hotspot on `wlan0`
- [x] Phone and laptop can join the AP and get a DHCP lease (iPhone verified; laptop not tested)
- [ ] DNS redirect works for captive-portal detection (NM shared mode dnsmasq, or custom), tested from iOS, Android, macOS, Windows (iOS done)
- [x] Wi-Fi scan list while AP is active. Expect limits. Document whether scanning is possible or must be done before starting the AP
- [ ] AP to client switch
  - [x] Time to switch
  - [ ] Failure handling when credentials are wrong
  - [x] Previous profile preserved when a new one fails
- [ ] Client to AP fallback after configured outage period
- [ ] Reconnect behavior after router reboot or signal loss
- [ ] Wi-Fi power save setting effect on latency and drops
- [x] Confirm AP and client mode cannot run together on this radio (expected, document). **Result: they can, on the same channel. See results**

- [ ] Concurrent AP + client hardening (kept as the design; see results)
  - [ ] Bring-up order at boot: client first vs AP first, repeated reboots
  - [ ] Client link stability under sustained download with a phone on the AP
  - [ ] AP follows client when the router changes channel
  - [ ] Power save on vs off with both interfaces up
  - [ ] Fallback to AP-only when the concurrent AP fails to start
  - [ ] (Stretch, future) Repeat on an original Zero W, and check `dmesg | grep brcmfmac` chip variant per board

Decides: portal design (scan before AP), recovery thresholds, whether NM alone is enough.

## Spike 6: Read-only root and persistent config

Goal: validate the storage design before building the image.

- [x] Try the Raspberry Pi OS overlay filesystem option and a manual read-only root with tmpfs mounts. Compare complexity (overlay works with `recurse=0`; manual RO root not needed)
- [x] Separate writable config partition (tested as loop image)
  - [x] Choose filesystem (ext4 vs others) and mount options
  - [x] Test write temp file, `fsync`, atomic `rename`, `fsync` directory
- [ ] Pull-the-plug test during repeated config writes (manual, run 20+ cycles). Check config validity after each
- [x] tmpfs sizes for `/tmp`, `/run`, logs, image buffers against the free RAM from Spike 1
- [x] journald in RAM only. Confirm no routine SD writes (`iostat`, `/proc/diskstats` before and after a long run)
- [x] NetworkManager profile storage location under read-only root. Where do profiles persist?

Decides: image partition layout and how profiles and identity files persist.

## Spike 7: Time and TLS

Goal: avoid cert failures after boot with no RTC.

- [x] Time at boot before network (fake-hwclock behavior)
- [x] Time-to-sync with `systemd-timesyncd` or chrony after Wi-Fi connects
- [ ] Confirm a TLS handshake fails with a bad clock, and verify the agent can wait for sync before connecting (TLS failure confirmed; wait-for-sync not yet tested)
- [x] Test behavior when NTP is blocked on the network. Decide fallback (e.g. server-provided time via HTTPS `Date` header)

Decides: startup ordering and whether the agent needs a time-sync gate.

## Spike 8: Cross-compile toolchain

Goal: reliable builds from the Mac for ARMv6 hard-float.

- [x] Hello-world C++ with libpng built for the Zero W. Try a Docker buildx or cross toolchain against the Pi OS sysroot
- [x] Confirm the binary runs on the device. Note ABI and glibc mismatches
- [x] Go portal: `GOOS=linux GOARCH=arm GOARM=6` hello-world HTTP server. Note binary size and idle RSS
- [ ] Static vs dynamic linking tradeoffs for each
- [ ] Time a full build from clean

Decides: build tooling for `edge/` and CI.

## Spike 9: Boot to display and runtime footprint

Goal: realistic idle numbers for the production shape.

- [ ] Minimal systemd unit that starts the renderer test program at boot and shows an image
- [ ] Time from power to first pixel
- [ ] Idle RSS, CPU, and temperature with renderer, agent stub, and NetworkManager running
- [ ] Minimal list of services that can be disabled safely, and the measured gain from each

Decides: Phase 1 image contents, realistic memory budget for agent and renderer.

## Spike 10: Recovery inputs and IPC

Smaller checks. Do these last.

- [ ] Check whether the Zero W GPIO header is populated and which pin to use for a recovery button
- [ ] Button read via `libgpiod`: short press, long press, held at boot
- [ ] Agent to renderer handoff options for a 4–8 MiB buffer: in-process library, Unix socket, shared memory. Measure copy time on the Zero W

Decides: recovery trigger design and the agent/renderer interface.

## Suggested order

1. Spike 1 (baseline), then Spike 8 (toolchain), so later spikes can use compiled test programs.
2. Spike 2 (display) and Spike 3 (PNG) together.
3. Spike 4 (network) once there is a local HTTPS and MQTT test server on the Mac.
4. Spike 5 (AP) once the second access path works.
5. Spikes 6, 7, 9, 10.

## Open questions

- Which Raspberry Pi OS release is flashed? It affects NetworkManager defaults and the display stack.
- Is the GPIO header soldered?
- Can the Pi be reached by USB gadget Ethernet or a wired adapter for AP-mode testing?
- Is a USB-powered pull-the-plug rig available, e.g. a switched power strip or USB switch, for the power-loss tests?
