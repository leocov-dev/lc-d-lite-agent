# zram swap for D-Lite (Raspberry Pi OS trixie, read-only root, Pi Zero 2 W 512 MB)

Research date: 2026-12-07. Primary sources were read directly: the `raspberrypi/rpi-swap` git repo (cloned at commit dc2c7aa, release 1.2.4, 2026-07-07), `RPi-Distro/pi-gen` master (ef670ac, 2026-11-30), and the Raspberry Pi kernel defconfigs on branch `rpi-6.12.y`.

## 1. What stock Raspberry Pi OS trixie ships for swap

### Takeaway
Trixie replaces dphys-swapfile with Raspberry Pi's own `rpi-swap` package (plus `rpi-loop-utils`). `rpi-swap` is a systemd generator layered on Debian's `systemd-zram-generator`. Its default `Mechanism=auto` means `zram+file`: a zram device sized at 1x RAM (capped at 2048 MiB), with `/var/swap` on the SD card as the **writeback** target. A timer writes idle pages to that file 180 min after boot and every 24 h after that. The generator also sets `vm.page-cluster=0`. It does **not** set a compression algorithm, so the kernel default applies, which is zstd on Raspberry Pi kernels. It does not change swappiness.

### Cited Findings
- pi-gen trixie `stage2/01-sys-tweaks/00-packages` installs `rpi-swap rpi-loop-utils` (alongside `raspberrypi-sys-mods`). No other swap or zram references appear in stages 0-3 or export-image. — [pi-gen stage2 00-packages](https://github.com/RPi-Distro/pi-gen/blob/master/stage2/01-sys-tweaks/00-packages)
- `rpi-swap` `debian/control`: `Depends: rpi-loop-utils, systemd-zram-generator, rpi-systemd-config, ack`; `Provides/Conflicts/Replaces: dphys-swapfile`. `rpi-loop-utils` depends on `systemd, inotify-tools`. Maintainer: Richard Oliver (Raspberry Pi). — [rpi-swap debian/control](https://github.com/raspberrypi/rpi-swap/blob/main/debian/control)
- Changelog: 1.0.0 was the initial trixie release. 1.1.0 renamed the config sections to `[Main]`/`[File]`/`[Zram]` and moved writeback config into `[Zram]`. 1.2.0 (2025-08-18) added "Disable readahead for zram configs" and static `rpi-zram-writeback.service`/`rpi-remove-swap-file@.service` units. 1.2.2 (2026-01-06) added "Mark pages idle after writeback". 1.2.3 (2026-04-21) added "Order swap units after their backing mount". 1.2.4 (2026-07-07) added non-UTF8 support. — [rpi-swap debian/changelog](https://github.com/raspberrypi/rpi-swap/blob/main/debian/changelog)
- The README describes four mechanisms. zram is compressed swap in RAM "to limit SD card writes". File-based is a swap file on disk. Hybrid is zram+file, where writeback occasionally moves idle pages to disk. `none` "disables swap functionality ... Any existing swap files will be automatically removed." `rpi-swap` is intended to replace `dphys-swapfile`. — [rpi-swap README](https://github.com/raspberrypi/rpi-swap)
- Raspberry Pi engineer Richard Oliver, 7 Oct 2025, on the trixie launch post: "zram-swap is enabled by default in the released image. It's configured by the 'rpi-swap' package and the default is a 'zram+file' configuration." A user in the same comments notes "/etc/dphys-swapfile does not exist anymore". — [Raspberry Pi news: Trixie (2 Oct 2025), comments](https://www.raspberrypi.com/news/trixie-the-new-version-of-raspberry-pi-os/)
- The shipped `/etc/rpi/swap.conf` (all defaults are commented out): `[Main] #Mechanism=auto`; `[File] #Path=/var/swap #RamMultiplier=1 #MaxSizeMiB=2048 #MaxDiskPercent=50 #FixedSizeMiB=`; `[Zram] #RamMultiplier=1 #MaxSizeMiB=2048 #FixedSizeMiB= #WritebackTrigger=auto #WritebackInitialDelay=180min #WritebackPeriodicInterval=24h`. — [rpi-swap etc/rpi/swap.conf](https://github.com/raspberrypi/rpi-swap/blob/main/etc/rpi/swap.conf)
- `swap.conf(5)` says `auto` "At present, this defaults to 'zram+file', but the default may change in future releases. If you require a specific mechanism to always be used, set it explicitly." Under `zram+file`, the file "is not used as a traditional swap device; instead, zram occasionally writes idle pages to it". `WritebackTrigger=auto` currently means `timer`. Config search paths are `/etc/rpi/`, `/run/rpi/`, `/usr/local/lib/rpi/`, `/usr/lib/rpi/` plus `swap.conf.d/*.conf` drop-ins under each, with systemd-style precedence (drop-ins win; the last file name in sort order wins). — [rpi-swap man/man5/swap.conf.5](https://github.com/raspberrypi/rpi-swap/blob/main/man/man5/swap.conf.5)
- zram sizing script `rpi-desired-zram-size`: size = MemTotal(MB) × `RamMultiplier` (default 1), capped by `MaxSizeMiB` (default 2048); `FixedSizeMiB` overrides both. — [rpi-swap usr/lib/rpi-swap/bin/rpi-desired-zram-size](https://github.com/raspberrypi/rpi-swap/blob/main/usr/lib/rpi-swap/bin/rpi-desired-zram-size)
- Generator behaviour (`/usr/lib/systemd/system-generators/rpi-swap-generator`):
  - For `zram` and `zram+file` it writes `/run/systemd/zram-generator.conf.d/20-rpi-swap-zram0-ctrl.conf` containing `[zram0] host-memory-limit=none, fs-type=swap, zram-size=<MiB>` (plus `writeback-device=/dev/disk/by-backingfile/...` for zram+file).
  - It generates `dev-zram0.swap` with `Priority=100`, which requires `systemd-zram-setup@zram0.service`.
  - It writes `/run/sysctl.d/70-rpi-swap.conf` with `vm.page-cluster=0`.
  - For `zram+file` it also pulls in `rpi-resize-swap-file.service` and `rpi-setup-loop@<file>.service` (a loop device on `/var/swap`), and adds the `rpi-zram-writeback.timer`.
  - For `zram` and `none`, if `/var/swap` exists it enables `rpi-remove-swap-file@….service` (`rm -f`) via `multi-user.target.wants`.
  - No `compression-algorithm` and no swappiness are ever written.
  - [rpi-swap-generator](https://github.com/raspberrypi/rpi-swap/blob/main/lib/systemd/system-generators/rpi-swap-generator)
- The vendor drop-in `/usr/lib/systemd/zram-generator.conf.d/20-rpi-swap-zram0-ctrl.conf` contains `[zram0] host-memory-limit=0, fs-type=none`, with the comment "Disable zram0 unless configuration explicitly requested". The generator's `/run` copy with the same file name overrides it at boot. — [rpi-swap lib/systemd/zram-generator.conf.d](https://github.com/raspberrypi/rpi-swap/blob/main/lib/systemd/zram-generator.conf.d/20-rpi-swap-zram0-ctrl.conf)
- Unit roles:
  - `rpi-resize-swap-file.service` (oneshot, `DefaultDependencies=no`, after `systemd-remount-fs`) sizes the file.
  - `rpi-zram-writeback.service` runs `echo idle > /sys/block/zram0/writeback` and then `echo all > /sys/block/zram0/idle`, conditioned on `/sys/block/zram0/writeback` existing.
  - `rpi-setup-loop@.service` is a `losetup` wrapper.
  - `rpi-remove-swap-file@.service` runs `rm -f`.
  - [rpi-swap lib/systemd/system](https://github.com/raspberrypi/rpi-swap/tree/main/lib/systemd/system)
- Config changes need a reboot: "While systemctl daemon-reload will regenerate systemd units based on the new configuration, it does not stop existing swap units or start new ones." — [rpi-swap-generator(8)](https://github.com/raspberrypi/rpi-swap/blob/main/man/man8/rpi-swap-generator.8)
- `zram-generator.conf(5)` defaults:
  - `zram-size` is `min(ram / 2, 4096)` when rpi-swap is not in use.
  - `compression-algorithm`, if unset, uses the kernel default. It accepts a space-separated list; the extra algorithms become recompression algorithms, and parameters go in parentheses.
  - `swap-priority` is 100.
  - `writeback-device` is optional.
  - Config is read from `/usr/lib`, `/usr/local/lib`, `/etc` and `/run` `systemd/zram-generator.conf[.d/*.conf]`. Drop-ins are sorted by file name across all directories, and the last one wins per option. The `systemd.zram` kernel cmdline overrides the files.
  - [zram-generator.conf(5)](https://man.archlinux.org/man/zram-generator.conf.5.en)
- Older releases (bookworm and earlier) used `dphys-swapfile` with `/etc/dphys-swapfile`, a 100 MB file swap on the SD card by default. The trixie comments above confirm that file is gone. — [Raspberry Pi trixie post comments](https://www.raspberrypi.com/news/trixie-the-new-version-of-raspberry-pi-os/)

### Inferences
- Because D-Lite builds from pi-gen stage2, `rpi-swap` is most likely already installed in our image. The units we mask (e.g. `rpi-resize-swap-file.service`) come from it. Masking that unit does **not** disable the generator. In default `zram+file` mode, the masked resize service is a hard dependency (`Requires=`) of the loop service, so zram setup probably fails and we end up with "no swap". That matches the observed state, but it is a brittle way to get there. We should set `Mechanism=` explicitly instead of masking.
- On overlayroot, the default `zram+file` would create `/var/swap` in the **tmpfs upper layer**: a RAM-backed "disk" file used for zram writeback, which is pure waste. Never leave the mechanism on `auto` in a read-only-root image.

### Gaps
- I did not confirm which `rpi-swap` version is in the current trixie apt archive (the repo is at 1.2.4).
- I did not check whether any Raspberry Pi meta-package (e.g. `raspberrypi-sys-mods`) Depends on `rpi-swap`, which would block purging it.

## 2. Zram-only configuration on a read-only root, install in pi-gen, overlayroot

### Takeaway
Keep `rpi-swap` and add a drop-in `/etc/rpi/swap.conf.d/50-d-lite.conf` with `[Main] Mechanism=zram` and a `[Zram]` size. Set the algorithm, if we want to override zstd, in a separate `zram-generator` drop-in that sorts after `20-`. Add swappiness in `/etc/sysctl.d`. Everything is generated into `/run` at early boot, so a read-only root and overlayroot are fine. The alternative is to purge `rpi-swap`/`rpi-loop-utils` and configure plain `systemd-zram-generator` directly, which has fewer moving parts and drops the `ack`, `inotify-tools` and loop-utils deps.

### Cited Findings
- `Mechanism=zram`: "A compressed RAM-based swap device is created. No swap file is used." The `[File]` options "are disregarded for mechanisms that don't involve a file (e.g. 'zram'), and any existing file will be removed to free up disk space." — [swap.conf(5)](https://github.com/raspberrypi/rpi-swap/blob/main/man/man5/swap.conf.5)
- In `zram` mode the generator skips swap-file sizing (`CONF_SWAPSIZE=0`), creates no loop or writeback units, and only adds the `rm -f` service if `/var/swap` already exists. — [rpi-swap-generator](https://github.com/raspberrypi/rpi-swap/blob/main/lib/systemd/system-generators/rpi-swap-generator)
- All generated output goes to the systemd generator dirs, `/run/systemd/zram-generator.conf.d/` and `/run/sysctl.d/`, which are tmpfs. The only reads are the config under `/etc/rpi` (and `/usr/lib/rpi`, …) and `/proc/meminfo`. — [rpi-swap-generator](https://github.com/raspberrypi/rpi-swap/blob/main/lib/systemd/system-generators/rpi-swap-generator)
- The man page recommends prefixing drop-in names with two digits and a dash, and making local changes through drop-ins rather than editing the main file. — [swap.conf(5)](https://github.com/raspberrypi/rpi-swap/blob/main/man/man5/swap.conf.5)
- In zram-generator, drop-ins from all directories are merged and sorted by file name, and the last one wins per option. — [zram-generator.conf(5)](https://man.archlinux.org/man/zram-generator.conf.5.en)

### Inferences (proposed config; validate on device)
- Option A, keep `rpi-swap` (smallest change from stock). The pi-gen stage stays as is: `rpi-swap` is already installed in stage2. Add these files in our custom stage:
  - `/etc/rpi/swap.conf.d/50-d-lite.conf`:
    ```ini
    [Main]
    Mechanism=zram
    [Zram]
    FixedSizeMiB=256
    ```
  - Optional: `/etc/systemd/zram-generator.conf.d/30-d-lite.conf`, which sorts after rpi-swap's `/run/.../20-rpi-swap-zram0-ctrl.conf`, so only the keys set here override it:
    ```ini
    [zram0]
    compression-algorithm=zstd
    ```
    Or `lz4`, or `lz4 zstd` for recompression; see section 4. Do not set `zram-size` or `host-memory-limit` here, or it will fight rpi-swap.
  - `/etc/sysctl.d/90-d-lite-zram.conf`: `vm.swappiness=100` (see section 4). `vm.page-cluster=0` is already written by rpi-swap.
  - Unmask `rpi-resize-swap-file.service` and stop masking other rpi-swap units. In `zram` mode they are not pulled in, and masking them only hides misconfiguration. Make sure no `/var/swap` exists in the image. Otherwise, on overlayroot, the `rm` service would only whiteout it in the tmpfs upper layer each boot, which is harmless but pointless.
- Option B, plain zram-generator. In the stage: `apt-get purge rpi-swap rpi-loop-utils` and `apt-get install systemd-zram-generator`. Then add `/etc/systemd/zram-generator.conf`:
  ```ini
  [zram0]
  zram-size = 256
  compression-algorithm = zstd
  swap-priority = 100
  ```
  Add a sysctl drop-in with `vm.page-cluster=0` and `vm.swappiness`. Risk: the README warns of a "known issue on package removal" (not detailed in what I read), and a meta-package might depend on rpi-swap (section 1 gap).
- Overlayroot is set up in the initramfs before systemd starts, so generators see the merged `/etc` (the image's lower layer). Config baked into the image applies on every boot, and nothing writes to `/data` or the SD card. zram itself uses no filesystem.
- Do not use `zram+file` with `/data` as the writeback target. That would add SD writes and loop-device complexity, which the brief forbids.

### Gaps
- Not verified on hardware: `zramctl`/`swapon --show` output on the D-Lite image with these drop-ins.
- I did not read the README's "Known issue on package removal" text in full.

## 3. Kernel support (rpi-v6 / v7 / v8)

### Takeaway
All Raspberry Pi kernels build zram as a module (`CONFIG_ZRAM=m`) with the lz4, zstd and lzo backends compiled in. The default compressor is **zstd**. Writeback and multi-compression (recompression) are enabled. zswap is built in, but zswap and PSI are off by default.

### Cited Findings
- `arch/arm/configs/bcmrpi_defconfig` (Pi Zero W, rpi-v6), `arch/arm/configs/bcm2709_defconfig` (Pi 2/3/Zero 2 W, rpi-v7), `arch/arm/configs/bcm2711_defconfig`, `arch/arm64/configs/bcm2711_defconfig` (rpi-v8) and `arch/arm64/configs/bcm2712_defconfig` (Pi 5) all contain `CONFIG_ZRAM=m`, `CONFIG_ZRAM_BACKEND_LZ4=y`, `CONFIG_ZRAM_BACKEND_ZSTD=y`, `CONFIG_ZRAM_BACKEND_LZO=y`, `CONFIG_ZRAM_DEF_COMP_ZSTD=y`, `CONFIG_ZRAM_WRITEBACK=y`, `CONFIG_ZRAM_MULTI_COMP=y`, `CONFIG_ZSWAP=y`, `CONFIG_PSI=y`, `CONFIG_PSI_DEFAULT_DISABLED=y` and `CONFIG_MEMCG=y`. — [raspberrypi/linux rpi-6.12.y bcm2709_defconfig](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm/configs/bcm2709_defconfig) (same lines in the [bcmrpi](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm/configs/bcmrpi_defconfig), [arm64 bcm2711](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm64/configs/bcm2711_defconfig) and [bcm2712](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm64/configs/bcm2712_defconfig) defconfigs)
- The `rpi-swap` README lists "A kernel with zram support, standard in Raspberry Pi OS" as a requirement. — [rpi-swap README](https://github.com/raspberrypi/rpi-swap)
- The algorithm can only be changed before init: "once the device is initialised there is no way to change compression algorithm". Recompression needs `CONFIG_ZRAM_MULTI_COMP` and supports up to three secondary algorithms by priority. — [kernel zram docs](https://docs.kernel.org/admin-guide/blockdev/zram.html)

### Inferences
- `CONFIG_ZSWAP_DEFAULT_ON` does not appear in the defconfigs, so zswap should be off by default. zswap in front of zram double-compresses and should stay off. Verify with `cat /sys/module/zswap/parameters/enabled` on the device.
- PSI is compiled in but disabled. Using PSI (for systemd-oomd or our own pressure-based restart) requires `psi=1` in `cmdline.txt`.

### Gaps
- I checked the `rpi-6.12.y` defconfigs only. If trixie has moved to a newer kernel branch, re-check them (very likely unchanged).

## 4. Size, algorithm and sysctl tuning for a 512 MB browser device

### Takeaway
Size zram at about 50-60% of RAM (200-256 MiB of uncompressed capacity), not rpi-swap's 1x default. Use zstd (the kernel default, best ratio; ratio matters most at 512 MB) on the Zero 2 W. Consider lz4 on the single-core ARM11 Zero W if CPU stalls show up. Recommended sysctls: `vm.page-cluster=0` (rpi-swap already sets it) and `vm.swappiness` of 100-150, starting at 100 and measuring. Leave the watermark knobs at their defaults unless measurement shows kswapd stalls.

### Cited Findings
- Kernel zram doc: "There is little point creating a zram of greater than twice the size of memory since we expect a 2:1 compression ratio." — [kernel zram docs](https://docs.kernel.org/admin-guide/blockdev/zram.html)
- Fedora defaults: 50% of RAM, capped at 4 GiB, created by zram-generator at early boot, with higher priority than disk swap. The sizing is deliberately conservative because of "swap thrashing that is CPU- and memory-bound". A 200% size was considered reasonable at 2:1 compression. — [Fedora Changes/SwapOnZRAM](https://fedoraproject.org/wiki/Changes/SwapOnZRAM)
- The rpi-swap `[Zram] RamMultiplier` doc: actual RAM use is "typically around 50% with 2x compression safely assumed". "Values above 2.0 are not recommended, as poor compression could cause the zram device to consume all available RAM." — [swap.conf(5)](https://github.com/raspberrypi/rpi-swap/blob/main/man/man5/swap.conf.5)
- vm docs:
  - `swappiness` (0-200, default 60) is "the rough relative IO cost of swapping and filesystem paging". For in-memory swap such as zram/zswap "values beyond 100 can be considered"; the example is swap IO 2x faster than filesystem IO, giving 133.
  - `page-cluster`: "Zero disables swap readahead completely" (default 3 = 8 pages).
  - `watermark_scale_factor` defaults to 10 (0.1% of memory) and its maximum is 3000.
  - `watermark_boost_factor` defaults to 15000, and 0 disables it.
  - [kernel vm sysctl docs](https://docs.kernel.org/admin-guide/sysctl/vm.html)
- rpi-swap sets `vm.page-cluster=0` for zram because it "reduces latency with minimal throughput impact on compressed RAM swap devices". — [rpi-swap-generator(8)](https://github.com/raspberrypi/rpi-swap/blob/main/man/man8/rpi-swap-generator.8)
- Community and desktop practice: Pop!_OS uses `vm.swappiness=180` and `vm.page-cluster=0` for zram, as reported via the Arch Wiki in a search summary. I could not fetch the Arch Wiki directly (bot block), so treat this as secondary. — [Arch Wiki zram](https://wiki.archlinux.org/title/Zram); a Bazzite issue reports latency gains with `page-cluster=0` — [ublue-os/bazzite#1570](https://github.com/ublue-os/bazzite/issues/1570)
- Algorithm speed and ratio: no authoritative Pi benchmark found. On x86 lzbench, lz4 is much faster than zstd while zstd-1 gives a better ratio. One forum comment says lz4 is close to lzo on a Pi. — [lzbench](https://github.com/inikep/lzbench); [Phoronix forum thread](https://www.phoronix.com/forums/forum/software/mobile-linux/1086709-zram-will-see-greater-performance-on-linux-5-1-it-changed-its-default-compressor?p=1087173). A Pi blog claims lz4 is "the only sensible choice" on low-clock Pis like the Zero 2 W, but it is unbenchmarked opinion. — [pidiylab](https://pidiylab.com/setting-up-zram-on-raspberry-pi/)

### Inferences
- Budget: about 424 MiB MemTotal, with a browser private heap of about 83 MiB and shmem of about 32 MiB as the compressible candidates. Only the cold part will swap out. A 256 MiB disksize is a ceiling that cannot be filled in practice. A smaller size (128-192 MiB) bounds the worst case: at an assumed 2:1, 192 MiB stored costs about 96 MiB of RAM. A disksize does not reserve RAM, so oversizing mostly costs table metadata (section 5); the real risk is thrashing, not the size itself.
- Algorithm: the Zero 2 W (4× Cortex-A53) has spare cores while the page sits idle. Ratio matters more than speed at 512 MB, so start with zstd (no config needed). If on-device tests show jank on page reload, try `lz4`, or `lz4 zstd`, which recompresses idle/huge pages with zstd. Recompression is not automatic: it needs a periodic `echo "type=idle" > /sys/block/zram0/recompress` (and `idle` marking) from the agent or a timer. On the single-core ARM11 Pi Zero W, prefer lz4.
- Swappiness: 100 is the neutral "swap cost equals file IO cost" setting. Because the root is read-only (ext4/squashfs on SD), file pages (WebKit .so, ICU data) dropped from page cache must be re-read from the SD card, which is slow. Compressing cold anonymous pages instead is usually better, which argues for 100-150 rather than 180+. Measure reload latency and `pgmajfault` at 60, 100 and 150.
- Watermarks: leave them at defaults. Raising `watermark_scale_factor` (e.g. to 100-200) wakes kswapd earlier and could smooth allocation spikes during reloads, but that is unproven for this workload.

### Gaps
- I found no measured lz4/zstd/lzo-rle numbers on a Cortex-A53 or ARM11 in the kernel zram path.
- I found no ChromeOS-official current defaults for algorithm or swappiness.

## 5. zram overhead, compression ratios for browser heaps, CPU cost

### Takeaway
An idle zram device costs about 0.1% of its disksize (about 256 KiB for 256 MiB). Used memory is `mem_used_total` from `mm_stat`, which includes zsmalloc fragmentation and metadata. Browser heaps typically compress about 3:1, with 2:1 as a safe planning figure. CPU cost on the A53 is unmeasured for our case.

### Cited Findings
- "zram uses about 0.1% of the size of the disk when not in use so a huge zram is wasteful". `mm_stat` fields: `orig_data_size`, `compr_data_size`, `mem_used_total` (including "allocator fragmentation and metadata overhead"), `mem_used_max`, `same_pages` (no memory allocated) and `huge_pages` (incompressible). `mem_limit` caps the compressed memory and can be changed at runtime. — [kernel zram docs](https://docs.kernel.org/admin-guide/blockdev/zram.html)
- Fedora's feature owner observed about 0.04% overhead when unused, versus the documented 0.1%. Memory is allocated on demand. — [Fedora Changes/SwapOnZRAM](https://fedoraproject.org/wiki/Changes/SwapOnZRAM)
- ChromeOS: in a 2017 chromium-os-discuss thread, a Google-affiliated commenter says 3:1 is typical and 4:1 a practical upper bound. Mike Frysinger suggests `swap stop` for users who prefer losing tabs to swap storms. The thread is old, so current settings may differ. — [chromium-os-discuss: Do we know the current ZRAM settings?](https://groups.google.com/a/chromium.org/g/chromium-os-discuss/c/kIIPNMdZrNA/m/A3V8FoeMBwAJ)
- zstd real-world ratio is "commonly ~1:3", from the Arch Wiki via a search snippet (not fetched directly). — [Arch Wiki zram](https://wiki.archlinux.org/title/Zram)

### Inferences
- If about 50 MiB of cold WebKit heap and shmem swaps at 3:1, it costs about 17 MiB of zram pool and frees about 33 MiB net, roughly two extra full reloads of headroom at 15 MiB per reload. This is a modest gain. zram does not fix the per-reload leak, so the restart policy is still needed.
- Expose `/sys/block/zram0/mm_stat` in the agent's diagnostics to measure the real ratio.

### Gaps
- I found no published zsmalloc per-page metadata figure beyond the 0.1% idle number, and no WebKit-specific compression ratio data.

## 6. Interaction with OOM tooling and MemAvailable-based restart logic

### Takeaway
MemAvailable excludes swap. With zram it rises when cold pages move out, but the zram pool itself counts as used memory. The agent's `MemAvailable < 80 MB` restart rule still works, but with zram it can trip later, after the system is already compressing hot pages, so add a swap or pressure signal. Neither systemd-oomd nor earlyoom is needed. systemd-oomd also requires PSI, which is disabled by default on Raspberry Pi kernels.

### Cited Findings
- `/proc/meminfo` MemAvailable: "An estimate of how much memory is available for starting new applications, without swapping." — [kernel proc docs](https://docs.kernel.org/filesystems/proc.html)
- Raspberry Pi kernels: `CONFIG_PSI=y` with `CONFIG_PSI_DEFAULT_DISABLED=y` (enable with `psi=1` on the kernel cmdline). — [raspberrypi/linux bcm2709_defconfig](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm/configs/bcm2709_defconfig)
- ChromeOS guidance (2017) acknowledges swap storms as the failure mode with zram on low-memory devices. — [chromium-os-discuss thread](https://groups.google.com/a/chromium.org/g/chromium-os-discuss/c/kIIPNMdZrNA/m/A3V8FoeMBwAJ)

### Inferences
- Keep the MemAvailable threshold, but add one of the following:
  - (a) Restart when `SwapFree` falls below about 25% of zram disksize, or when `mm_stat mem_used_total` exceeds a cap.
  - (b) Enable PSI (`psi=1`) and restart when `/proc/pressure/memory` `some avg10` stays above a threshold for N seconds. This is the most direct thrash signal.
  - Optionally set `/sys/block/zram0/mem_limit` (e.g. 96M) as a hard ceiling so a bad compression ratio cannot eat RAM. Neither rpi-swap nor zram-generator exposes it in config, so writing it would take a small `ExecStartPost` drop-in on `systemd-zram-setup@zram0.service`; verify that the ordering works with zram-generator.
- systemd-oomd is overkill for a single-app kiosk. It needs PSI, cgroup v2 and units in slices, and is a separate package in Debian. earlyoom duplicates what the agent already does (it kills rather than restarting cleanly). The agent's own restart logic is the better owner, but it must watch swap or PSI once zram exists.
- Recalibrate the 80 MB threshold after enabling zram: measure MemAvailable at the point where reload jank becomes visible.

### Gaps
- I did not verify that systemd-oomd ships as a separate package in trixie (memory only), or earlyoom's swap-related defaults.
- I have no on-device data yet on how MemAvailable, SwapFree and PSI move during the 15 MB-per-reload leak with zram enabled.
