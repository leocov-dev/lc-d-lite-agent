# gpu_mem and CMA on Raspberry Pi boards with full KMS (vc4-kms-v3d), trixie, kernel 6.12+/6.18

Research date: 2026-12-07. Primary sources: Raspberry Pi documentation repo (asciidoc), raspberrypi/firmware overlay README, raspberrypi/linux `rpi-6.12.y` device-tree sources and Kconfig, trixie `raspi-firmware` package (1:1.20260915-1, inspected directly), Raspberry Pi forum posts by engineers (jamesh, dom, 6by9).

## Q1. Default gpu_mem per board, and is it in effect under vc4-kms-v3d?

### Takeaway
On boards with less than 1 GB the default is 64 MB, and on boards with 1 GB or more it is 76 MB. The firmware applies the value whatever the kernel display driver is, including full KMS, which is why the Zero 2 W shows a 64 MB split. Pi 5 ignores gpu_mem.

### Cited Findings
- "For Raspberry Pi devices with less than 1 GB of memory, the default is `64`; for Raspberry Pi devices with 1 GB or more of memory the default is `76`." — [RPi docs, legacy_config_txt/memory.adoc](https://github.com/raspberrypi/documentation/blob/develop/documentation/asciidoc/computers/legacy_config_txt/memory.adoc) (rendered: [Legacy config.txt options](https://www.raspberrypi.com/documentation/computers/legacy_config_txt.html))
- `gpu_mem`, `gpu_mem_256/512/1024` are now documented only on the "Legacy config.txt options" page. The current config.txt "Memory options" section lists only `total_mem`. — [config_txt/memory.adoc](https://github.com/raspberrypi/documentation/blob/develop/documentation/asciidoc/computers/config_txt/memory.adoc)
- "Raspberry Pi 5 does not allocate GPU memory on behalf of the OS, so the following settings have no effect." — [legacy_config_txt/memory.adoc](https://github.com/raspberrypi/documentation/blob/develop/documentation/asciidoc/computers/legacy_config_txt/memory.adoc)
- `gpu_mem_512` "sets the GPU memory in megabytes for Raspberry Pi devices with 512 MB of memory. It is ignored if memory size is not 512 MB. This overrides `gpu_mem`." `gpu_mem_1024` applies to boards with 1 GB or more. — same source
- A Zero 2 W user on a current OS (Sep 2024) saw `vcgencmd get_mem gpu` report 64 MB, the default. — [Forum: Zero 2 W memory split](https://forums.raspberrypi.com/viewtopic.php?t=376632)
- On a Pi with trixie (Oct 2025), a user observed GPU memory at "the default 76MB". — [Forum: Trixie GPU Memory](https://forums.raspberrypi.com/viewtopic.php?t=392385)
- The user's own measurement on the Zero 2 W (from the task brief, not an external source): 64 MB split and 424 MB MemTotal with vc4-kms-v3d active. This confirms the default is in effect under KMS.

### Inferences
- gpu_mem is a firmware carve-out that the firmware takes before Linux starts, so it does not depend on the kernel display driver. KMS does not shrink it.
- In this image the Zero W, Zero 2 W and Pi 3A+ have 512 MB (default 64). The Pi 3B/3B+ and every Pi 4 have 1 GB or more (default 76). The Pi 5 has no split.

### Gaps
- No official changelog says when the 1 GB+ default became 76 (it was 64 or 76 depending on era). The docs give no date.

## Q2. Under full KMS, what does the VideoCore firmware still use gpu_mem for?

### Takeaway
Engineers say that on bookworm and trixie gpu_mem is "not really used". Camera and codec buffers moved to CMA (Pi 0–4) or to system memory (Pi 5). What still uses gpu_mem is the firmware's own heap: the legacy camera stack, the hardware video encoder/decoder (MMAL/OMX-era paths) and firmware housekeeping. The vc4 GL/KMS driver does not use gpu_mem at all.

### Cited Findings
- 6by9 (RPi engineer, Apr 2025, Zero 2 W thread): "gpu_mem assigns memory to the firmware, not to the vc4 GL driver." He also said that raising it means "you're just stealing memory from the kernel." In that thread, gpu_mem=256 on a Zero 2 W made `gbm_surface_lock_front_buffer()` return NULL in kmscube, and lowering it to 128 fixed the problem. — [Forum: kmscube on Pi Zero 2](https://forums.raspberrypi.com/viewtopic.php?t=386438)
- jamesh (RPi engineer, 2 Oct 2025): "There is no point in setting GPU memory when using the latest OS, its not really used AFAIK." He also called CMA "what the graphics drivers now use". — [Forum: Trixie GPU Memory](https://forums.raspberrypi.com/viewtopic.php?t=392385)
- dom (RPi engineer, 2 Oct 2025): on bookworm and trixie, camera and codec buffers "switched to using cma (pi0-4) or system (pi5 which has iommus) memory". He also said "Unused gpu memory is just wasted." Large gpu_mem values can stop the Pi booting because "gpu, cma, the firmware code and the arm kernel all need to live in the bottom 1GB of ram." — same thread
- A forum answer in the same search results summarizes that the only remaining users are "the legacy camera stack, and the hardware video encoder and decoder". This was surfaced by the search; I did not confirm the author's role. — [Forum search result, Trixie GPU Memory thread](https://forums.raspberrypi.com/viewtopic.php?t=392385)
- Official docs: "On legacy kernels, the memory allocated to the GPU is used for display, 3D, codec and camera purposes as well as some basic firmware housekeeping." Also: "The camera stack (libcamera) on Raspberry Pi OS uses Linux CMA memory to allocate buffers instead of GPU memory." — [legacy_config_txt/memory.adoc](https://github.com/raspberrypi/documentation/blob/develop/documentation/asciidoc/computers/legacy_config_txt/memory.adoc)
- Official docs: "On Raspberry Pi 4 the 3D component of the GPU has its own memory management unit (MMU), and does not use memory from the `gpu_mem` allocation. Instead memory is allocated dynamically within Linux." — same source
- At boot, the firmware (start.elf) "will take over control of the HDMI system, read the EDID block from any attached displays, and show the rainbow screen". KMS later takes over. — [RPi white paper: Troubleshooting KMS HDMI output (PDF)](https://pip-assets.raspberrypi.com/categories/1259-audio-camera-and-display/documents/RP-004341-WP-2-Troubleshooting%20KMS%20HDMI%20output.pdf)
- HDMI CEC under KMS is implemented in the kernel vc4 HDMI driver: `CONFIG_DRM_VC4_HDMI_CEC` ("Broadcom VC4 HDMI CEC Support"), enabled `=y` in `bcm2709_defconfig`. `vc4_hdmi.c` calls `vc4_hdmi_cec_init()` for every HDMI variant, including `bcm2835_variant` (the Pi 0–3 HDMI). — [raspberrypi/linux rpi-6.12.y drivers/gpu/drm/vc4/Kconfig](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/drivers/gpu/drm/vc4/Kconfig), [vc4_hdmi.c](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/drivers/gpu/drm/vc4/vc4_hdmi.c), [bcm2709_defconfig](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm/configs/bcm2709_defconfig)

### Inferences
- For this image, which has no camera, no video decode, no audio, and display, 3D, HDMI hotplug, EDID and CEC all in the kernel (vc4/v3d), the firmware's runtime need for gpu_mem is roughly its own code, heap and early boot framebuffer. That is close to the 16 MB minimum.
- Cog/WPE uses Mesa vc4 (Pi 0–3) or v3d (Pi 4/5) through DRM, and those drivers allocate from Linux CMA, not gpu_mem. So the 72 MB of WebKit GPU buffers the user measured come from CMA and would not be affected by lowering gpu_mem.

### Gaps
- No engineer post lists exactly what the firmware still allocates from gpu_mem at runtime under KMS on Pi 0–3 (for example clock/power mailbox services or the vchiq heap).
- I found no source saying whether the firmware still touches CEC under KMS, for example its own CEC init before handover. The kernel driver owns `/dev/cec0` either way.

## Q3. Is gpu_mem=16 safe on Zero W / Zero 2 W / Pi 3 / Pi 4? Cut-down firmware: what it disables, is it in trixie, known breakage?

### Takeaway
gpu_mem=16 is the documented minimum and the only way to select the cut-down firmware (`start_cd.elf`/`fixup_cd.dat`, `start4cd.elf`/`fixup4cd.dat` on Pi 4). Those files ship in trixie's `raspi-firmware` package and are copied to `/boot/firmware`. The cut-down firmware removes codecs, 3D (firmware-side) and debug logging, and limits only the early boot framebuffer to 1080p at 16 bpp. Under KMS the kernel can still drive up to 4K at 32 bpp. A 2020 kernel bug broke cut-down boots; it was fixed in Jan 2021. I found no 2023–2026 reports of gpu_mem=16 breaking KMS HDMI.

### Cited Findings
- "Cut-down firmware (`start*cd.elf` and `fixup*cd.dat`) cannot be selected this way [start_file] – the system will fail to boot. The only way to enable the cut-down firmware is to specify `gpu_mem=16`. The cut-down firmware removes support for codecs, 3D and debug logging as well as limiting the initial early-boot framebuffer to 1080p @16bpp – although KMS can replace this with up to 32bpp 4K framebuffer(s) at a later stage as with any firmware." — [RPi docs, config_txt/boot.adoc](https://github.com/raspberrypi/documentation/blob/develop/documentation/asciidoc/computers/config_txt/boot.adoc) (rendered: [config.txt](https://www.raspberrypi.com/documentation/computers/config_txt.html))
- "The minimum value is `16`, however this disables certain GPU features." — [legacy_config_txt/memory.adoc](https://github.com/raspberrypi/documentation/blob/develop/documentation/asciidoc/computers/legacy_config_txt/memory.adoc)
- The firmware for Pi 5 / 500 / CM5 lives in the bootloader EEPROM. These boards "ignore the `start*.elf` and `fixup*.dat` files in the boot partition". — [config_txt/boot.adoc](https://github.com/raspberrypi/documentation/blob/develop/documentation/asciidoc/computers/config_txt/boot.adoc)
- Trixie `raspi-firmware` 1:1.20260915-1 (archive.raspberrypi.com, armhf, `Architecture: all`) installs `start_cd.elf`, `fixup_cd.dat`, `start4cd.elf` and `fixup4cd.dat`, among others, under `/usr/lib/raspi-firmware/`. Its postinst runs `cp -r /usr/lib/raspi-firmware/* /boot/firmware/`, so the cut-down files land on the boot partition. — direct inspection of [raspi-firmware_1.20260915-1_all.deb](https://archive.raspberrypi.com/debian/pool/main/r/raspi-firmware/raspi-firmware_1.20260915-1_all.deb); upstream file list: [raspberrypi/firmware boot/](https://github.com/raspberrypi/firmware/tree/master/boot)
- User cleverca22 (Sep 2024): "if you set gpu_mem=16 in config.txt, then the bootloader will automatically switch to the start_cd.elf firmware", which is "the 'cut down' firmware that has fewer features and uses less ram at runtime". — [Forum: Zero 2 W memory split](https://forums.raspberrypi.com/viewtopic.php?t=376632)
- Historical bug, now fixed (kernel 5.10, Dec 2020 to Jan 2021). 6by9: "You'll be using gpu_mem=16 or similar and triggering the cutdown firmware, so it doesn't have MMAL or vcsm". A double free in the error path broke boot. After commit "staging/mmal-vchiq: Fix incorrect static vchiq_instance" 6by9 said (6 Jan 2021): "Yes, cutdown firmware / gpu_mem=16 should work again now with that patch." A user then confirmed gpu_mem=16 on a Pi 4B and three other models. — [Forum: Moving Linux Kernel to 5.10, page 17](https://forums.raspberrypi.com/viewtopic.php?t=288234&start=400)
- Measured on a Zero 2 W running trixie (Pi OS Lite, kernel 6.18 era): `gpu_mem=16` gives "464 MiB (+48)" visible memory. — [zwindler/kubesolo-pizero](https://github.com/zwindler/kubesolo-pizero). That setup was headless and later turned KMS off.
- A Zero 2 W trixie 64-bit write-up (2026) reports MemTotal went from ~415 Mi to ~462 Mi with gpu_mem=16, and CMA from 256 MB to 64 MB after it also removed vc4-kms-v3d. It says gpu_mem=16 is "effective once KMS is off" but gives no reasoning, and this contradicts the official docs, which say KMS works with cut-down firmware. — [matterbridge.io Zero 2 W setup](https://matterbridge.io/Raspi-zero-2w-matterbridge.html)
- vc4-kms-v3d overlay: "NB The firmware will not allow this overlay to load on a Pi with less than 512MB as memory is too tight." All target boards have at least 512 MB. — [firmware boot/overlays/README](https://github.com/raspberrypi/firmware/blob/master/boot/overlays/README)

### Inferences
- With full KMS, the cut-down firmware's "no 3D" applies to the firmware's own (legacy) 3D. Mesa vc4/v3d drive the V3D block directly from the kernel. The docs' note that "KMS can replace this with up to 32bpp 4K framebuffer(s)" means the 1080p/16 bpp limit only affects the rainbow screen and early console before vc4 loads. Pi 4 at 4K under KMS should still work, per the docs.
- Lost features that matter here: hardware H.264/MPEG decode and encode (MMAL/V4L2 codecs that depend on firmware) and the legacy camera. Video playback is out of scope for v1, but future audio/video features would need gpu_mem restored to the default. Note that DAKboard pages with video widgets would then decode in software anyway, since WebKit on this image does not use the firmware codecs. That last point is an inference I have not verified.
- Expected gain on 512 MB boards (64 to 16): +48 MB MemTotal, matching the kubesolo measurement. On 1 GB+ boards (76 to 16): +60 MB, a smaller share of total RAM.
- A safe per-board approach is `gpu_mem=16` under `[all]`. Pi 5 ignores it harmlessly. Alternatively use `gpu_mem_512=16` to apply it only on 512 MB boards and leave 1 GB+ boards at the default.
- A field test on each board is still needed. Points to check: HDMI hotplug after boot, CEC (`cec-ctl`), the 4K mode on Pi 4, and boot on a Zero W (BCM2835, v6 kernel).

### Gaps
- I found no 2023–2026 engineer post that endorses gpu_mem=16 with full KMS on trixie. The official docs only imply it works ("as with any firmware").
- I found no report specifically about CEC with the cut-down firmware. Because CEC is a kernel driver under KMS, I expect no impact, but this is unverified.
- I found no report of the cut-down firmware being tested on a Zero W or Pi 3 with kernel 6.12+.

## Q4. Pi 5: does gpu_mem apply?

### Takeaway
No. Pi 5 does not allocate GPU memory for the OS, and its firmware lives in EEPROM, so `start_cd.elf` is never used. Camera and codec buffers use system memory through IOMMUs.

### Cited Findings
- "Raspberry Pi 5 does not allocate GPU memory on behalf of the OS, so the following settings have no effect." — [legacy_config_txt/memory.adoc](https://github.com/raspberrypi/documentation/blob/develop/documentation/asciidoc/computers/legacy_config_txt/memory.adoc)
- The Pi 5 ignores `start*.elf`/`fixup*.dat` in the boot partition. — [config_txt/boot.adoc](https://github.com/raspberrypi/documentation/blob/develop/documentation/asciidoc/computers/config_txt/boot.adoc)
- dom: "system (pi5 which has iommus) memory" is used for camera and codecs. — [Forum: Trixie GPU Memory](https://forums.raspberrypi.com/viewtopic.php?t=392385)
- `vc4-kms-v3d-pi5` sets CMA to 64 MB (`&frag0 { size = <(64*1024*1024)>; }`). — [raspberrypi/linux rpi-6.12.y vc4-kms-v3d-pi5-overlay.dts](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm/boot/dts/overlays/vc4-kms-v3d-pi5-overlay.dts)

### Inferences
- Do not tune anything memory-related for the Pi 5. The 64 MB CMA is already small, and V3D on the Pi 5 has an MMU.

### Gaps
- None material.

## Q5. CMA: default size with vc4-kms-v3d, cma-xxx parameter, reusability, risks of lowering

### Takeaway
On Pi 0–3 the `vc4-kms-v3d` overlay sets CMA to 256 MB. That explains the user's 256 MB on the Zero 2 W: the base DT default is 64 MB, and `cma-overlay.dts` keeps 256 MB "for backwards compatibility". On the Pi 4 the overlay asks for 512 MB minus 4 MB, and on the Pi 5 for 64 MB. CMA can be set with `dtoverlay=vc4-kms-v3d,cma-NNN` or `cma-size=<bytes>`. CMA memory counts in MemTotal and can be reused by movable pages (page cache, anonymous user memory), so lowering CMA does **not** raise MemTotal. It only lets more memory serve unmovable kernel allocations, and it shrinks the pool that Pi 0–3 vc4 GPU buffers must fit in. vc4 on Pi 0–3 has no GPU MMU, so all BOs (framebuffers, textures, binner memory) need contiguous CMA, and running out gives "vc4_bo_create: Failed to allocate from CMA" and hangs or freezes.

### Cited Findings
- Base DT: `cma: linux,cma { compatible = "shared-dma-pool"; size = <0x4000000>; /* 64MB */ reusable; linux,cma-default; }`. — [raspberrypi/linux rpi-6.12.y bcm283x.dtsi](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm/boot/dts/broadcom/bcm283x.dtsi)
- `cma-overlay.dts` (included by `vc4-kms-v3d-overlay.dts`): "The default size when using this overlay is 256 MB and should be kept as is for backwards compatibility." It sets `size = <0x10000000>`. Overrides: `cma-512 … cma-64`, `cma-size` ("in bytes, 4MB aligned"), and `cma-default` (drops the size override, which reverts to the 64 MB DT default). — [cma-overlay.dts](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm/boot/dts/overlays/cma-overlay.dts), [vc4-kms-v3d-overlay.dts](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm/boot/dts/overlays/vc4-kms-v3d-overlay.dts)
- `vc4-kms-v3d-pi4-overlay.dts`: `&frag0 { size = <((512-4)*1024*1024)>; };`. — [vc4-kms-v3d-pi4-overlay.dts](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm/boot/dts/overlays/vc4-kms-v3d-pi4-overlay.dts)
- Overlay README for vc4-kms-v3d (Pi 0–3) lists `cma-512 … cma-192` as "(needs 1GB)", and `cma-128`, `cma-96`, `cma-64` with no RAM note. For `vc4-kms-v3d-pi4` all sizes are listed without the 1 GB note. — [firmware boot/overlays/README](https://github.com/raspberrypi/firmware/blob/master/boot/overlays/README)
- Standalone `cma` overlay: "Set custom CMA sizes, only use if you know what you are doing, might clash with other overlays like vc4-fkms-v3d and vc4-kms-v3d." Set the parameter on `vc4-kms-v3d` itself instead. — same README
- Kernel Kconfig `CMA`: "CMA reserves a region of memory and allows only movable pages to be allocated from it. This way, the kernel can use the memory for pagecache and when a subsystem requests for contiguous area, the allocated pages are migrated away to serve the contiguous request." — [raspberrypi/linux rpi-6.12.y mm/Kconfig](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/mm/Kconfig)
- jamesh (Oct 2025) suggested adjusting CMA, for example `dtoverlay=vc4-kms-v3d,cma-128`, as the graphics-memory knob. — [Forum: Trixie GPU Memory](https://forums.raspberrypi.com/viewtopic.php?t=392385)
- Official docs: Pi 4 V3D has its own MMU. Implied by contrast: earlier models do not. — [legacy_config_txt/memory.adoc](https://github.com/raspberrypi/documentation/blob/develop/documentation/asciidoc/computers/legacy_config_txt/memory.adoc)
- CMA exhaustion reports (older, 2019–2022): "vc4_bo_create -> Failed to allocate from CMA" with Chromium/VLC/Kodi; graphics froze. popcornmix's first response: "Does increasing cma help?" One user found 256M fixed it where 128M did not (CM3+, Weston 720x480, kernel 4.14/4.19). — [raspberrypi/firmware#1247](https://github.com/raspberrypi/firmware/issues/1247)
- Debian bug #980536: "raspi-firmware: CMA=64M too small for 4K display and vc4.ko in 5.10 kernel". The screen went blank with the CMA allocation error. — [Debian bug 980536](https://bugs.debian.org/cgi-bin/bugreport.cgi?bug=980536) (seen via search results; not fetched in full)
- More reports of the error with Chromium/Firefox on Pi 3B. A forum fix for a Pi 4 Chromium/YouTube hang was `cma=256M`. — [Forum: Failed to allocate from CMA](https://forums.raspberrypi.com/viewtopic.php?t=285068), [Forum: RPI4 chromium hang](https://forums.raspberrypi.com/viewtopic.php?t=257198) (both via search snippets, older era)
- Another trixie Zero 2 W write-up: removing vc4-kms-v3d took `CmaTotal` from 256 MB to 64 MB. — [matterbridge.io](https://matterbridge.io/Raspi-zero-2w-matterbridge.html)

### Inferences
- The 256 MB default on 512 MB Pi 0–3 is a one-size, backward-compatible value from the overlay, not a value tuned for 512 MB boards. It is about 60% of the Zero 2 W's 424 MB MemTotal.
- Because CMA is reusable, the 256 MB is not "lost": page cache and user anonymous memory (WebKit's JS heap, malloc) can live there. Costs of an oversized CMA on a 512 MB board:
  1. Unmovable kernel allocations (slab, page tables, network buffers, kernel stacks) and pinned pages can only use the roughly 170 MB outside CMA.
  2. The kernel watermark/compaction logic treats CMA-free pages specially, so the system can hit memory pressure or OOM with plenty of `CmaFree`. This is general kernel behavior and is not covered by a Pi-specific source here.
  3. A GPU allocation must migrate movable pages out first, which adds latency.
  So lowering CMA mainly rebalances memory. It does not add usable MemTotal.
- Sizing for a 1080p Cog/WPE on Pi 0–3: one 1920x1080 XRGB8888 buffer is about 8.3 MB. The scanout plus the WPE/Cog swapchain (2–3 buffers) is about 17–25 MB, plus tiles, textures, binner overflow (vc4 allocates binner BOs from CMA) and fragmentation headroom. The user measured about 72 MB of V3D BOs. cma-128 leaves about 1.8x headroom over the measured peak, and cma-96 about 1.3x. Pages with heavier images or animations, or higher resolutions such as 1920x1200, could exhaust a small pool. Exhaustion shows as rendering freezes or blank output, not graceful degradation.
- A reasonable change for 512 MB Pi 0–3 is `dtoverlay=vc4-kms-v3d,cma-128`, keeping 256 MB as an escape hatch. Validate with `CmaFree` from `/proc/meminfo` and the DRM BO stats (`/sys/kernel/debug/dri/0/bo_stats` on vc4) during long runs on heavy DAKboard layouts.
- Pi 4: the 508 MB default request applies to 1 GB+ boards. The one-image config should not force a small CMA there, so apply `cma-*` only under `[pi0]`/`[pi02]`/`[pi3]`-type conditional sections, or use the `vc4-kms-v3d` parameter only in the Pi 0–3 sections. Pi 4 v3d has an MMU, so it needs CMA only for scanout buffers and similar contiguous allocations.

### Gaps
- I found no Raspberry Pi engineer statement explaining why 256 MB was chosen for Pi 0–3 under vc4-kms-v3d, beyond "backwards compatibility".
- I found no source on whether the firmware clamps the Pi 4 508 MB request on 1 GB boards.
- I found no 2023–2026 measurement of CMA usage by Cog/WPE or Chromium on a Zero 2 W at 1080p, other than the user's own 72 MB.

## Q6. Measured MemTotal/MemAvailable gains from lowering gpu_mem under KMS

### Takeaway
gpu_mem 64 to 16 on a Zero 2 W gives about +47–48 MiB MemTotal (two independent 2026 trixie measurements). Changing CMA size does not change MemTotal.

### Cited Findings
- Zero 2 W, trixie (kernel 6.18 era), `gpu_mem=16`: visible memory "464 MiB (+48)". With audio, camera/display detection, KMS and BT also off: 462 MiB visible, 130 MiB used, 332 MiB available (headless). — [zwindler/kubesolo-pizero](https://github.com/zwindler/kubesolo-pizero)
- Zero 2 W, trixie 64-bit: MemTotal "~415 Mi → ~462 Mi" ("+47 Mi usable RAM") with gpu_mem=16 plus KMS removed. — [matterbridge.io](https://matterbridge.io/Raspi-zero-2w-matterbridge.html)

### Inferences
- In both measurements the MemTotal gain is about 48 MB, which equals 64 − 16. That fits CMA being counted inside MemTotal. The user's 424 MB on 32-bit armhf should become about 472 MB.
- MemAvailable rises by about the same 48 MB, plus anything a smaller CMA frees for unmovable allocations (indirect effect).

### Gaps
- I found no measurement of gpu_mem=16 with KMS active and a browser running. Both data points are headless. No published MemAvailable comparison isolates the gpu_mem change alone.
