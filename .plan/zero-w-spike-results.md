# Zero W Spike Results

Results for [zero-w-spikes.md](zero-w-spikes.md). One section per spike.

## Spike 1: Baseline inventory

**Date:** 2026-11-28. **Board:** Raspberry Pi Zero 2 W Rev 1.0 (`display-cast-relay-002`). **Script:** `edge/spikes/01-baseline/run.sh`.

| Item | Result |
|---|---|
| OS | Raspbian GNU/Linux 13 (trixie), pi-gen reference image 2026-10-06, **stage4 (desktop), not Lite** |
| Kernel | 6.18.50+rpt-rpi-v7, `armv7l` |
| Userland | `armhf`, built for ARMv6 + VFPv2 (`/bin/ls`: `Tag_CPU_arch: v6`), so the same binaries run on Zero W |
| Firmware | 2026-09-14, a86983925695 |
| RAM | 424 MB total, 64 MB GPU split, ~245 MB available at idle with desktop running. 424 MB zram swap |
| Health | 43–46 °C idle, `throttled=0x0` |
| Boot | 41.7 s (6.2 s kernel + 35.4 s userspace). NetworkManager 17 s, cloud-init 4.5 s |
| Default target | `graphical.target` (lightdm running) |
| Network | NetworkManager 1.52.1 active. dhcpcd and systemd-networkd inactive. wpa_supplicant used by NM |
| NM profiles | Imager-created Wi-Fi comes from netplan YAML in `/etc/netplan/` and is rendered to `/run/NetworkManager/system-connections/`. Profiles made with `nmcli` go to `/etc/NetworkManager/system-connections/`. netplan CLI not installed |
| glibc / libstdc++ | 2.41 / 6.0.33 (GCC 14) |
| Libraries present | libpng 1.6.48, libcurl 8.14.1, OpenSSL 3.5.7, libdrm 2.4.134. libmosquitto not installed |
| Storage | `/` ext4 rw, `/boot/firmware` vfat rw, 32 GB SD card |
| Other | cloud-init present (Imager first-boot config). Serial console on `ttyS0` at 115200 |

Running services worth stripping later: lightdm, accounts-daemon, avahi-daemon, bluetooth, packagekit, udisks2, rpcbind, nfs-blkmap, cloud-init, cron.

**Verdict:** baseline known. Cross-compile target is armhf ARMv6, glibc ≤ 2.41, GCC 14 libstdc++. Image is the desktop edition. Performance work is deferred; reflash to Lite when Phase 1 starts.

**Feeds Spike 6:** NM profile location depends on how the profile was created (netplan vs `nmcli`). The read-only design must pick one path.

## Spike 8: Cross-compile toolchain

**Date:** 2026-11-28. **Board:** Zero 2 W. **Files:** `edge/spikes/08-toolchain/` (`./build.sh` builds image and binaries into `out/`).

**Approach:** Docker image (`debian:trixie`, native arm64 on the Mac via colima) with clang + lld. Sysroot unpacked by `mmdebstrap --variant=extract` from the same apt sources as the device (`raspbian.raspberrypi.com` + `archive.raspberrypi.com`), so no qemu. Flags: `--target=arm-linux-gnueabihf -march=armv6kz -mfpu=vfp -mfloat-abi=hard -marm -fuse-ld=lld`. CMake toolchain file at `/opt/toolchain.cmake` in the image.

| Check | Result |
|---|---|
| C++ + libpng | 14 KB PIE, `Tag_CPU_arch: v6`, Thumb-1 only, VFPv2. Max symbol GLIBC_2.34. Runs on device |
| libpng round trip, 1920×1080 RGB | Pixels identical. Encode ~640 ms, decode 146 ms (synthetic image, Zero 2 W) |
| Go HTTP server | `CGO_ENABLED=0 GOARCH=arm GOARM=6`, 5.5 MB static stripped, 5.1 MB RSS idle. Runs on device |

**Gotchas:**
- The Raspbian archive key has a SHA-1 self-signature. Debian trixie's default verifier `sqv` rejects it since 2026-02-01. The image uses `gpgv` (as the device does); signatures are still verified. Keys are copied from the device into `keys/`.
- `--variant=extract` skips usrmerge, so the sysroot needs `lib`, `bin`, `sbin` symlinks to `usr/`. Without them lld cannot resolve `libc.so`'s linker script.
- Debian's Go in the image is 1.24.4. Pin a newer Go when the portal starts.

**Not yet done:** static vs dynamic linking tradeoffs; timed clean build.

**Verdict:** toolchain works. Dynamic linking against the device's own libraries is fine for now.

## Spike 5: NetworkManager AP and recovery

**Date:** 2026-11-28. **Board:** Zero 2 W. Wi-Fi chip BCM43430A1, firmware `brcm/brcmfmac43430-sdio` 7.45.96.s1 (2023-06-14) — the same chip and firmware file as the original Zero W. **Files:** `edge/spikes/05-ap/` (`ap.sh` subcommands, `portal.py` stand-in portal, `dnsq.py` DNS check). Run over the serial console. All changes undone afterwards (`ap.sh undo`).

**Setup:** NM connection, open AP, `802-11-wireless.mode ap`, `ipv4.method shared` (NM starts its own dnsmasq for DHCP and DNS). Captive DNS via `/etc/NetworkManager/dnsmasq-shared.d/*.conf` with `address=/#/10.42.0.1`. Python HTTP server on :80 answers every path with a non-success page. SSID `Kiosk-Setup-XXXX` from the last 4 hex digits of the wlan0 MAC.

| Check | Result |
|---|---|
| Hotspot via `nmcli` on `wlan0` | Works. Up in 1.0–3.2 s |
| Phone joins, DHCP | iPhone (iOS 18.7) joined and got a lease. A second iOS 11.6.1 device also probed. Laptop not tested |
| Captive portal detection | iOS 18.7 opens the portal sheet. Android, macOS, Windows not tested |
| Scan while AP active | Works (3.2 s). AP stays up. Scanning before starting the AP is not required |
| AP → client switch | 6.2–10.4 s (open network) |
| Client → AP switch | 1.0 s |
| Bad replacement profile | Missing SSID fails after 25.5 s with a clear error. Old profile untouched; reconnected 1.3 s after the bad one was removed. Wrong-password case not tested (needs a test AP we control) |
| **AP + client at the same time** | **Works.** Driver reports `#{managed} <= 1, #{AP} <= 1, #channels <= 1`. A second interface (`iw dev wlan0 interface add uap0 type __ap`) ran the AP while `wlan0` stayed on HomeNet with internet and SSH. iPhone got the captive portal on it. Constraint: AP must be on the client's channel. Restarting the AP briefly put `wlan0` DORMANT; it recovered in a few seconds |
| Wi-Fi power save | On by default (`iw dev wlan0 get power_save`). Effect not measured |
| Regulatory domain | `US` (set via `cfg80211.ieee80211_regdom=US` in cmdline) |

**Gotchas:**
- The `dnsmasq-shared.d` captive config applies to every NM shared-mode AP. It must point at the AP's own IP, so use one fixed AP address (10.42.0.1). With a second AP on 10.43.0.1, the phone resolved names to an unreachable address and no portal appeared.
- `iw` is in `/usr/sbin`, not on the dev user's PATH.
- Long serial bursts through the Feather bridge drop bytes. Fine for interactive use; avoid large outputs over serial.

**Verdict:** NetworkManager alone is enough for the setup AP, DHCP, and captive DNS. No hostapd or separate dnsmasq needed.

**Decision (2026-11-28):** keep concurrent AP + client as the commissioning approach, with exclusive AP-only fallback. Plan §4 and AGENTS.md updated.

**Superseded (2026-11-28, later):** concurrent mode is not implemented for now. The portal uses exclusive AP-only mode only.

**Zero W research (2026-11-28):**
- Same chip. This Zero 2 W loads `brcmfmac43430-sdio` for BCM43430/1, the same chip and firmware as the Zero W (and Pi 3B). Some Zero 2 W units use BCM43430B0 instead; check `dmesg | grep brcmfmac` on each board.
- Known to work on the Zero W since 2017 (Raspbian Stretch, hostapd, `ap0` virtual interface). Author's notes: AP follows wlan0's channel when the client roams, without dropping; start order mattered; after reboot one interface often failed to come up and needed a scripted down/up sequence.
- 2022 forum test (Buster, older firmware): Zero W Rev 1.1 brought both interfaces up, but the client link broke after sustained downloads and did not recover. A board labelled Zero 2 W Rev 1.0 was stable. Firmware version and service start order were called critical.
- A Pi 5 firmware (BCM43455, different chip) crashes in concurrent mode on trixie. Not our chip, but shows firmware regressions happen.
- Risks to test: start order at boot, client link stability under load, router channel changes, firmware updates. Power save may interact badly with concurrency (linux-wireless report on BCM43438; thread not readable).

**Not yet done:** client → AP fallback after outage period; reconnect after router reboot or signal loss; power-save effect; Android/macOS/Windows portal detection; wrong-password failure.

## Spike 7: Time and TLS

**Date:** 2026-11-28. **Board:** Zero 2 W. **Script:** `edge/spikes/07-time/run.sh` (`info`, `badclock`, `ntpblock`, `undo`). Changes were undone afterwards.

| Check | Result |
|---|---|
| Time services | `systemd-timesyncd` only (Debian pool). No `fake-hwclock`, no chrony. `systemd-time-wait-sync` installed but disabled. No RTC |
| Clock at boot before network | timesyncd advances the clock to its recorded timestamp, the mtime of `/var/lib/systemd/timesync/clock` (updated on each sync and on stop). This boot started ~51 min behind: the Pi had been off ~51 min. Without that file, the floor is the epoch |
| Time to sync after Wi-Fi connects | 15 s at boot (Wi-Fi up at 272.9 s, sync at 287.9 s). ~1 s on a timesyncd restart with network already up |
| TLS with clock in 2020 | Fails: `curl: (60) SSL certificate problem: certificate is not yet valid` |
| NTP blocked (nft drop udp/123) | No sync in 60 s. Clock sat at the recorded timestamp, not 2020 |
| HTTPS `Date` header fallback | Read with unverified TLS, set clock, then verified TLS succeeded |

**Design impact:**
- **Read-only root:** `/var/lib/systemd/timesync/` must live on the writable config partition (or a bind mount to it). Otherwise the floor is frozen at image build time and drifts further behind with every month in the field.
- **Short-lived certs:** after a long power-off, the recorded time can be older than a renewed server cert's notBefore (90-day and shorter certs). TLS then fails until NTP syncs. The agent must not treat that as a credential or pairing failure.
- **Startup gate:** enable `systemd-time-wait-sync.service` and order the agent `After=time-sync.target`, or have the agent check `NTPSynchronized` itself. Commissioning should show "waiting for network time" instead of a TLS error.
- **NTP blocked:** fall back to the management server's HTTPS `Date` header. Only move the clock forward, never earlier than the recorded floor, and retry verified TLS afterwards. An attacker on the network could feed a wrong forward time; bound it (e.g. reject jumps more than a year past the floor) and keep trying NTP.

**Not yet done:** test `systemd-time-wait-sync` ordering at boot; behaviour when the recorded timestamp is missing (fresh image).

## Spike 6: Read-only root and persistent config

**Date:** 2026-11-28. **Board:** Zero 2 W (desktop image). **Files:** `edge/spikes/06-readonly/` (`ro.sh` subcommands, `atomic.py`). Pi restored to a normal writable root afterwards; `overlayroot` package left installed.

**Setup tested:** Raspberry Pi OS overlay (`raspi-config nonint do_overlayfs 0`, which installs `overlayroot` and adds `overlayroot=tmpfs` to `cmdline.txt`). Writable config area: 64 MB ext4 image on the boot partition, loop-mounted at `/data` (stand-in for a real partition). Bind mounts from `/data` onto `/etc/NetworkManager/system-connections` and `/var/lib/systemd/timesync`.

| Check | Result |
|---|---|
| Overlay root | Works. Lower root `ro`, upper is tmpfs `tmpfs-root` sized 213 MB (half of RAM) |
| Writes outside `/data` | Lost on reboot (`/etc`, `/home/dev`, `/var/log` markers) as intended |
| Writes to `/data` | Persist across reboot |
| NM profiles via bind mount | `nmcli`-created profile saved to `/data` and survived reboot |
| timesyncd floor via bind mount | Clock file updated on `/data` and survived reboot |
| Atomic write (temp, fsync, rename, fsync dir) | 200/200 verified. Median 9.3 ms, p95 12.4 ms, max 30.9 ms |
| SD writes, 5 min idle in RO mode | Root partition 0 sectors. 74 sectors (37 KB) on the partition holding `/data` (timesync + ext4 commits) |
| Initramfs | `raspi-config` regenerated initramfs for all kernels, including the ARMv6 one for Zero W |

**Gotchas:**
- **overlayroot recurses by default.** With plain `overlayroot=tmpfs` it rewrites fstab: every other mount becomes `ro` with a tmpfs overlay on top, so `/data` and the bind mounts silently became RAM-only. Use `overlayroot=tmpfs:recurse=0`.
- **`do_overlayfs` also makes `/boot/firmware` read-only** (adds `ro` to its fstab line). Fine for production; it blocked the loop-image stand-in here.
- **`raspi-config` cannot turn the overlay off once `cmdline.txt` says `overlayroot=tmpfs:recurse=0`** (it matches the exact string). Edit `cmdline.txt` directly, or have the image build own this setting rather than raspi-config.
- **Changing the lower root while in overlay mode:** `mount -o remount,rw /media/root-ro` works; remounting it `ro` again failed with "busy". Reboot afterwards.
- **Netplan:** Imager-created Wi-Fi lives in `/etc/netplan/*.yaml` (root-only perms) and is rendered at boot. With the NM profile directory read-only, rendering failed and the CovFam network disappeared until the directory was writable. Production should not rely on netplan for Wi-Fi; the portal writes NM keyfiles to the config partition.
- **Desktop update notifier** (PackageKit refresh as uid 1000) filled 86 MB of the 213 MB RAM overlay with `/var/cache/apt` on every boot. Lite has no notifier, but disable PackageKit, `apt-daily*`, `man-db.timer`, `e2scrub_all.timer`, and `fstrim.timer` in the production image.

**Decisions this suggests for Phase 1:**
- Overlay: `overlayroot=tmpfs:recurse=0`, set by the image build.
- Config partition: ext4, `noatime`, its own partition (not a loop file), mounted at `/data`. Holds `nm-connections/`, `timesync/`, `device.json`, `identity/`, `provisioning/`.
- Bind mounts: `/data/nm-connections` → `/etc/NetworkManager/system-connections`, `/data/timesync` → `/var/lib/systemd/timesync`.
- Boot partition read-only in production.

**Not yet done:** pull-the-plug test (20+ cycles during writes); manual read-only root without overlayroot (not needed unless overlayroot causes problems); check RAM overlay size against the full app footprint (Spike 9).
