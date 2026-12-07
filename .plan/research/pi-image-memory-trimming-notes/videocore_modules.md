# VideoCore multimedia kernel modules on Raspberry Pi OS trixie (6.12 / 6.18): what loads, and is blacklisting safe for a KMS kiosk

Method: read the Raspberry Pi kernel source directly (branches `rpi-6.12.y`, `rpi-6.17.y`, `rpi-6.18.y`; `rpi-6.18.y` is the repo's default branch as of 2026-12), the defconfigs used for the `rpi-v6` (bcmrpi), `rpi-v7` (bcm2709), `rpi-v7l` (bcm2711) and `rpi-v8`/`2712` kernels, the device trees, the overlays README, the Raspberry Pi documentation source and `raspberrypi/utils`. Source file links point at `rpi-6.12.y` unless noted; the relevant code is the same on 6.17 and 6.18 (checked).

Short answer for the report writer:

| Module (`lsmod` / blacklist name) | `.ko` file | Pi Zero W / Zero 2 W / Pi 3 | Pi 4 | Pi 5 | Needed by kiosk? |
|---|---|---|---|---|---|
| `vchiq` | built-in (`CONFIG_BCM2835_VCHIQ=y`) | probes | probes | no DT node, does not probe | No, but cannot be blacklisted (built in) |
| `vc_sm_cma` | `vc-sm-cma.ko` | auto-loads | auto-loads | no | No |
| `bcm2835_mmal_vchiq` | `bcm2835-mmal-vchiq.ko` | loaded as dependency | same | no | No |
| `bcm2835_codec` | `bcm2835-codec.ko` | auto-loads | auto-loads | no | No (H.264 HW decode only) |
| `bcm2835_isp` | `bcm2835-isp.ko` | auto-loads | auto-loads | no | No (camera only) |
| `bcm2835_v4l2` | `bcm2835-v4l2.ko` | auto-loads (legacy camera) | auto-loads | no | No |
| `snd_bcm2835` | `snd-bcm2835.ko` | auto-loads even with `dtparam=audio=off` | same | no | No |
| `rpi_hevc_dec` | `rpi-hevc-dec.ko` | n/a (no node) | auto-loads (DT node enabled) | auto-loads | No |
| `pisp_be` (`CONFIG_VIDEO_RASPBERRYPI_PISP_BE=m`) | Pi 5 only | n/a | n/a | auto-loads (DT `status = "okay"`) | No |
| `bcm2835_unicam` / `rp1_cfe` | camera receivers | only via camera overlays | same | only via camera overlays | No (already off with `camera_auto_detect=0`) |
| `v4l2_mem2mem`, `videobuf2_*`, `videodev`, `mc` | V4L2 core | pulled in as deps of the above | same | same | No; unload automatically once nothing depends on them |

Blacklist (modprobe names; `modprobe` treats `-` and `_` as the same):
`vc_sm_cma bcm2835_mmal_vchiq bcm2835_codec bcm2835_isp bcm2835_v4l2 snd_bcm2835 rpi_hevc_dec pisp_be` (the last two only matter on Pi 4/5; harmless elsewhere). Do NOT touch `vc4`, `v3d`, `drm*`, `cec`, `snd_soc_hdmi_codec` unless HDMI audio is also turned off with `vc4-kms-v3d,noaudio` (see below).

## 1. Current module names, built-in vs module, and which boards auto-load them

### Takeaway
On 6.12 through 6.18, `vchiq` is built into every Raspberry Pi kernel, and when it probes it unconditionally registers five child devices on its own "vchiq bus": `vcsm-cma`, `bcm2835-codec`, `bcm2835-audio`, `bcm2835-camera`, `bcm2835-isp`. Each one emits `MODALIAS=vchiq:<name>`, so udev auto-loads every matching module on Zero W, Zero 2 W, Pi 3 and Pi 4, whatever config.txt says. Pi 5 has no `vchiq` DT node, so none of these load there. Instead its DT-enabled `hevc_dec` and `pisp_be` nodes load `rpi_hevc_dec` and `pisp_be`.

### Cited Findings
- All four defconfigs (`bcmrpi` = rpi-v6, `bcm2709` = rpi-v7, `bcm2711` = rpi-v7l, `bcm2712` = arm64 Pi 5 kernel) set `CONFIG_BCM2835_VCHIQ=y`, `CONFIG_SND_BCM2835=m`, `CONFIG_VIDEO_BCM2835=m`, `CONFIG_VIDEO_CODEC_BCM2835=m`, `CONFIG_VIDEO_ISP_BCM2835=m`, `CONFIG_VIDEO_BCM2835_UNICAM=m`, `CONFIG_DRM_VC4=m`, `CONFIG_DRM_VC4_HDMI_CEC=y`, `CONFIG_CMA_SIZE_MBYTES=5`. `bcm2711` and `bcm2712` also set `CONFIG_VIDEO_RPI_HEVC_DEC=m`; `bcm2712` adds `CONFIG_VIDEO_RASPBERRYPI_PISP_BE=m` and `CONFIG_VIDEO_RP1_CFE=m`. The same VCHIQ/codec/ISP/audio values are in `rpi-6.17.y` and `rpi-6.18.y` `bcm2709_defconfig`. — [bcmrpi_defconfig](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm/configs/bcmrpi_defconfig), [bcm2709_defconfig](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm/configs/bcm2709_defconfig), [bcm2711_defconfig](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm/configs/bcm2711_defconfig), [bcm2712_defconfig](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm64/configs/bcm2712_defconfig), [6.18 bcm2709_defconfig](https://github.com/raspberrypi/linux/blob/rpi-6.18.y/arch/arm/configs/bcm2709_defconfig)
- `BCM_VC_SM_CMA` and `BCM2835_VCHIQ_MMAL` are not in the defconfigs. They are `select`ed: `VIDEO_CODEC_BCM2835` and `VIDEO_ISP_BCM2835` select `BCM2835_VCHIQ_MMAL` (and `V4L2_MEM2MEM_DEV` / `VIDEOBUF2_DMA_CONTIG`), and `BCM2835_VCHIQ_MMAL` selects `BCM_VC_SM_CMA`. So both end up as modules. — [vc04_services Kconfig files](https://github.com/raspberrypi/linux/tree/rpi-6.12.y/drivers/staging/vc04_services)
- Module object names from the Makefiles: `snd-bcm2835.o`, `bcm2835-v4l2.o` (legacy MMAL camera), `vc-sm-cma.o`, `bcm2835-codec.o`, `bcm2835-isp.o`, `bcm2835-mmal-vchiq.o`, and `vchiq.o` (built in). HEVC: `rpi-hevc-dec.o` in `drivers/media/platform/raspberrypi/hevc_dec`. — [vc04_services/Makefile](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/drivers/staging/vc04_services/Makefile), [hevc_dec/Makefile](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/drivers/media/platform/raspberrypi/hevc_dec/Makefile)
- At the end of `vchiq_probe()`, the driver unconditionally calls `vchiq_device_register(&pdev->dev, "vcsm-cma")`, then `"bcm2835-codec"`, `"bcm2835-audio"`, `"bcm2835-camera"` and `"bcm2835-isp"`. The 6.17 and 6.18 code is the same (around line 1456). — [vchiq_arm.c 6.12](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/drivers/staging/vc04_services/interface/vchiq_arm/vchiq_arm.c), [vchiq_arm.c 6.18](https://github.com/raspberrypi/linux/blob/rpi-6.18.y/drivers/staging/vc04_services/interface/vchiq_arm/vchiq_arm.c)
- The vchiq bus uevent is `add_uevent_var(env, "MODALIAS=vchiq:%s", dev_name(...))`, so udev/kmod auto-load the matching module. — [vchiq_bus.c](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/drivers/staging/vc04_services/interface/vchiq_arm/vchiq_bus.c)
- The `vchiq` node (`mailbox@7e00b840`, `compatible = "brcm,bcm2835-vchiq"`) is in `bcm2835-rpi.dtsi`, which the Pi 0–3 DTs include. Pi 4 overrides it to `brcm,bcm2711-vchiq`. The Zero 2 W DT (`bcm2710-rpi-zero-2-w.dts`) and Pi 4 B DT reference `&vchiq` (audio pinctrl). — [bcm2835-rpi.dtsi](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm/boot/dts/broadcom/bcm2835-rpi.dtsi), [bcm2711-rpi-ds.dtsi](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm/boot/dts/broadcom/bcm2711-rpi-ds.dtsi), [bcm2710-rpi-zero-2-w.dts](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm/boot/dts/broadcom/bcm2710-rpi-zero-2-w.dts)
- Pi 5: grep of `bcm2712.dtsi`, `bcm2712-ds.dtsi`, `bcm2712-rpi.dtsi` and `bcm2712-rpi-5-b.dts` finds no `vchiq` node. `bcm2712-ds.dtsi` defines `hevc_dec: codec@800000` (`raspberrypi,hevc-dec`) with no `status` (so enabled), and `pisp_be@880000` with `status = "okay"`. — [bcm2712-ds.dtsi](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm64/boot/dts/broadcom/bcm2712-ds.dtsi)
- Pi 4: `bcm2711.dtsi` defines `hevc_dec: codec@7eb10000` (`brcm,bcm2711-hevc-dec`, `raspberrypi,hevc-dec`) with no `status`, so enabled; `rpi-hevc-dec` matches `raspberrypi,hevc-dec`. — [bcm2711.dtsi](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm/boot/dts/broadcom/bcm2711.dtsi), [hevc_d.c](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/drivers/media/platform/raspberrypi/hevc_dec/hevc_d.c)
- `bcm2835-isp` depends on `vc-sm-cma` for shared memory. — [LKML bcm2835-isp series, 2023](https://lkml.iu.edu/hypermail/linux/kernel/2311.1/07106.html)

### Inferences
- The names to use: `vchiq` (built in, so it cannot be blacklisted), `vc_sm_cma`, `bcm2835_mmal_vchiq`, `bcm2835_codec`, `bcm2835_isp`, `bcm2835_v4l2`, `snd_bcm2835`, `rpi_hevc_dec`. Names such as `bcm2835_vchiq`, `bcm2835_vc_sm_cma` and `rpivid_hevc` are old or wrong for 6.12+. (`rpivid` was the older out-of-tree HEVC name; on 6.12 the driver is `rpi-hevc-dec`.)
- `bcm2835_unicam` only loads when a camera overlay adds a `csi` node (`camera_auto_detect=1` or `dtoverlay=<sensor>`). With `camera_auto_detect=0` it should not load. A blacklist entry is harmless but not needed.
- `bcm2835_v4l2` (legacy MMAL camera) auto-loads through the vchiq bus on Pi 0–4 even without a camera. Its probe asks the firmware for cameras and fails, or registers nothing, when none is found (not verified on hardware).
- With `gpu_mem=16` (cut-down firmware, see section 2), the firmware does not provide codec or camera services, so `bcm2835_codec` / `bcm2835_isp` / `bcm2835_v4l2` should fail to probe. They are still loaded, which costs kernel memory and udev time.

### Gaps
- No measured `lsmod` from a stock trixie Zero 2 W image was found online. Confirm on the test Pi with `lsmod | grep -E 'vchiq|vc_sm|bcm2835|hevc|pisp|videobuf|v4l2'` and `dmesg | grep -iE 'vchiq|codec|isp|mmal'`.
- Did not verify whether `bcm2835_isp` / `bcm2835_codec` probe succeeds or fails with `gpu_mem=16`. A BalenaOS maintainer (2021, Pi 4, older kernel) reported a bcm2835-codec error "when the GPU mem is too low" and advised 64 MB — [balena forum, 2021 (older)](https://forums.balena.io/t/balenaos-2-73-1-rev1-for-rpi4-how-to-make-bcm2835-codec-working/289985/12).

## 2. Memory, CMA and gpu_mem each reserves, and whether it is held when idle

### Takeaway
None of these modules reserves a fixed carve-out of its own. The big reservations are `gpu_mem` (firmware carve-out, which the KMS kiosk does not need beyond the 16 MB minimum) and the CMA pool, which belongs to vc4/v3d. `vchiq` itself allocates about 272 KiB of coherent DMA memory for its slot ring at probe. `vc_sm_cma`, codec and ISP allocate buffers only when used. The idle cost of the modules is kernel text/data plus V4L2/videobuf2/media-controller core modules, `/dev/video*` nodes and the udev/probe work at boot. That cost is likely low single-digit MB at most, but I found no measured number.

### Cited Findings
- vchiq slot memory: `TOTAL_SLOTS = VCHIQ_SLOT_ZERO_SLOTS + 2 * 32`, `VCHIQ_SLOT_SIZE = 4096`; `slot_mem_size = PAGE_ALIGN(TOTAL_SLOTS * VCHIQ_SLOT_SIZE)` plus a small fragments area, allocated with `dmam_alloc_coherent` in `vchiq_platform_init()` (64 slots × 4 KiB = 256 KiB, plus a few zero slots). — [vchiq_arm.c](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/drivers/staging/vc04_services/interface/vchiq_arm/vchiq_arm.c), [vchiq_core.h](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/drivers/staging/vc04_services/interface/vchiq_arm/vchiq_core.h)
- `gpu_mem` default: 64 MB on boards with less than 1 GB, 76 MB on 1 GB or more. "To ensure the best performance of Linux, you should set gpu_mem to the lowest possible value." "The minimum value is 16, however this disables certain GPU features." "Raspberry Pi 5 does not allocate GPU memory on behalf of the OS, so the following settings have no effect." The camera stack (libcamera) uses Linux CMA, not GPU memory. — [RPi docs, legacy memory options (source)](https://github.com/raspberrypi/documentation/blob/master/documentation/asciidoc/computers/legacy_config_txt/memory.adoc)
- "The only way to enable the cut-down firmware is to specify gpu_mem=16. The cut-down firmware removes support for codecs, 3D and debug logging as well as limiting the initial early-boot framebuffer to 1080p @16bpp – although KMS can replace this with up to 32bpp 4K framebuffer(s) at a later stage as with any firmware." Pi 5 firmware lives in the bootloader EEPROM and ignores `start*.elf`. — [RPi docs, boot options (source)](https://github.com/raspberrypi/documentation/blob/master/documentation/asciidoc/computers/config_txt/boot.adoc)
- The kernel default CMA is `CONFIG_CMA_SIZE_MBYTES=5`. The real kiosk CMA comes from the `vc4-kms-v3d` overlay (`cma-64` … `cma-512`, `cma-size`, `cma-default` params). Pi 5 DT sets a 64 MB `linux,cma` pool (`bcm2712.dtsi`, `bcm2712-ds.dtsi`). Pi 4 32-bit limits CMA to the lower 768 MB. — [overlays README](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm/boot/dts/overlays/README), [bcm2712.dtsi](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm64/boot/dts/broadcom/bcm2712.dtsi), [bcm2711-rpi-ds.dtsi](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm/boot/dts/broadcom/bcm2711-rpi-ds.dtsi)
- The `vc4-kms-v3d` overlay "will not allow this overlay to load on a Pi with less than 512MB as memory is too tight". — [overlays README](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm/boot/dts/overlays/README)
- Community data point: a headless Zero 2 W write-up (2025) blacklisted `bcm2835_codec`, `bcm2835_isp`, `snd_bcm2835` and others (Bluetooth, drm, snd_*) and reports "the fully functional system now requires 83 Megabytes of RAM". No per-module or before/after figure. That setup also removes drm, so it does not fit a KMS kiosk. — [felsqualle.com, 2025](https://felsqualle.com/posts/2025/07/bts3-removing-unwanted-modules-for-headless-pi-zero/)
- DietPi blacklists `bcm2835_codec`, `bcm2835_v4l2`, `bcm2835_isp` when the camera is disabled. A user noted that video modules stayed loaded until `bcm2835_isp` was added. — [DietPi issue #4203](https://github.com/MichaIng/DietPi/issues/4203)

### Inferences
- The memory win on Pi 0–3 comes mostly from `gpu_mem=16`: 64 → 16 MB gives Linux about 48 MB more on a 512 MB board. Blacklisting the modules saves less (module text, V4L2 core, `/dev/video10-12,13-16,18,20-23,31`-style nodes and their vb2 queues) but removes boot-time probing and failure messages under cut-down firmware.
- `gpu_mem` has no effect on Pi 5. On Pi 4 the default is already lower (76 on ≥1 GB). `gpu_mem=16` on Pi 4 selects `start4cd.elf`, which the doc says works with KMS.

### Gaps
- No published before/after measurement for blacklisting just the VideoCore multimedia modules on bookworm/trixie was found. Measure on the Zero 2 W: `free -k` and `/proc/meminfo` (`MemAvailable`, `CmaFree`) plus `systemd-analyze blame` for `systemd-udev*`, with and without the blacklist.
- Did not find the per-module RAM size (`lsmod` size column) on a 32-bit trixie kernel; read it off the test Pi.

## 3. Is vchiq (or anything here) needed in a KMS system? vcgencmd, HDMI audio, CEC

### Takeaway
No. vc4 KMS, its HDMI CEC adapter (`/dev/cec0`) and vc4 HDMI audio are part of the `vc4` DRM driver and talk to the hardware and the firmware mailbox, not to vchiq. Current `vcgencmd` uses the `/dev/vcio` mailbox (`/dev/vcio_gencmd` first), not vchiq. The vchiq-based modules only provide MMAL video codec, ISP, legacy camera and the firmware ALSA device (`snd_bcm2835`). None of these is used by a Cog/WPE kiosk with audio off.

### Cited Findings
- CEC is compiled into vc4 (`CONFIG_DRM_VC4_HDMI_CEC=y`, `depends on DRM_VC4`, `select CEC_CORE`). `vc4_hdmi.c` calls `cec_register_adapter()` and does not reference vchiq. — [vc4 Kconfig](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/drivers/gpu/drm/vc4/Kconfig), [vc4_hdmi.c](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/drivers/gpu/drm/vc4/vc4_hdmi.c)
- `vcgencmd` opens `"/dev/vcio_gencmd"` then `"/dev/vcio"` and sends the `GET_GENCMD_RESULT` (0x00030080) mailbox property tag. `vcmailbox` uses `/dev/vcio`. `/dev/vcio` comes from `CONFIG_BCM_VCIO=y` (in bcm2709_defconfig). — [raspberrypi/utils vcgencmd.c](https://github.com/raspberrypi/utils/blob/master/vcgencmd/vcgencmd.c), [vcmailbox.c](https://github.com/raspberrypi/utils/blob/master/vcmailbox/vcmailbox.c)
- The VCHIQ Kconfig help says it is "used by audio/video and camera drivers as well as for implementing MMAL API". `VCHIQ_CDEV` (`/dev/vchiq`) "can be set to 'N' if the VideoCore communication is not needed by userspace". — [vc04_services/Kconfig](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/drivers/staging/vc04_services/Kconfig)
- HDMI audio under KMS is controlled from the vc4 overlay: `vc4-kms-v3d` params `audio` ("Enable or disable audio over HDMI (default "on")") and `noaudio` ("Disable all HDMI audio"). The Pi 4 overlay adds `audio1`. The RPi docs say: to disable HDMI audio, append `,noaudio` to the `dtoverlay=vc4-kms-v3d` line. — [overlays README](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm/boot/dts/overlays/README), [RPi docs audio (source)](https://github.com/raspberrypi/documentation/blob/master/documentation/asciidoc/computers/config_txt/audio.adoc)
- Older reports (2022–2023, Arch ARM / MagicMirror) say some `vcgencmd` display commands (`display_power`) do not work under full KMS. That is a KMS behavior, not a vchiq one. — [archlinuxarm forum](https://archlinuxarm.org/forum/viewtopic.php?p=69756), [MagicMirror forum](https://forum.magicmirror.builders/post/104582)

### Inferences
- vc4 HDMI audio is a separate ALSA card ("vc4-hdmi", via `snd_soc_hdmi_codec`/`snd_soc_core`), independent of `snd_bcm2835`. Blacklisting `snd_bcm2835` does not remove it. To drop it too, use `dtoverlay=vc4-kms-v3d,noaudio` (Pi 4: `vc4-kms-v3d-pi4,noaudio`). Do not blacklist `snd_soc_hdmi_codec` while vc4 audio is enabled, because vc4_hdmi registers the codec.
- `vcgencmd measure_temp`, `get_throttled` and similar keep working without any vchiq module. They need only `/dev/vcio` (built in).
- `vchiq` is built in, so it stays. Its cost is the ~272 KiB slot ring and one kernel thread. Removing it would need a custom DT overlay setting `&vchiq` `status = "disabled"` (no stock param exists). That is possible but not worth it, and it would make `snd_bcm2835`/MMAL blacklisting moot. Mark as optional, untested.

### Gaps
- Did not confirm on hardware that `cec-ctl` works with all vchiq children blacklisted. The code shows no dependency, but test on the Zero 2 W: `cec-ctl -d /dev/cec0 --playback -S`.

## 4. Does dtparam=audio=off stop snd_bcm2835 from loading on trixie?

### Takeaway
No. On 6.12+ `dtparam=audio` no longer toggles a DT node. It only rewrites kernel bootargs (`snd_bcm2835.enable_hdmi=0/1`, and on some boards `enable_headphones`). `snd_bcm2835` still auto-loads through the vchiq bus modalias, probes, and opens a VCHI context, but creates no cards. Blacklist it to stop the load.

### Cited Findings
- Base DT bootargs: `"coherent_pool=1M snd_bcm2835.enable_headphones=0 cgroup_disable=memory"` with comment "Disable audio by default". — [bcm270x.dtsi](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm/boot/dts/broadcom/bcm270x.dtsi)
- Zero 2 W override: `audio = <&chosen>,"bootargs{on='snd_bcm2835.enable_hdmi=1',off='snd_bcm2835.enable_hdmi=0'}"`. Pi 4 B: `bootargs{on='snd_bcm2835.enable_headphones=1 snd_bcm2835.enable_hdmi=1',off='... =0 ... =0'}`. — [bcm2710-rpi-zero-2-w.dts](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm/boot/dts/broadcom/bcm2710-rpi-zero-2-w.dts), [bcm2711-rpi-4-b.dts](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm/boot/dts/broadcom/bcm2711-rpi-4-b.dts)
- The overlays README says `audio`: "Set to "on" to enable the onboard ALSA audio interface (default "off")". — [overlays README](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/arch/arm/boot/dts/overlays/README)
- `snd_bcm2835_alsa_probe()` checks `enable_hdmi` / `enable_headphones` module params to decide which child cards to add. It always calls `bcm2835_devm_add_vchi_ctx(dev)`. The device itself is registered unconditionally by `vchiq_probe` (section 1). — [bcm2835.c](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/drivers/staging/vc04_services/bcm2835-audio/bcm2835.c)
- The RPi docs example config comments `dtparam=audio=on` as "# Enable audio (loads snd_bcm2835)". That wording is older than the vchiq-bus change and misleading for 6.12. — [RPi docs config.txt](https://www.raspberrypi.com/documentation/computers/config_txt.html)

### Inferences
- With `dtparam=audio=off` on Zero 2 W, `snd_bcm2835` still loads and registers zero ALSA cards. Blacklisting is safe and does not affect vc4 HDMI audio.

### Gaps
- Not verified on hardware that the module stays loaded with zero cards (versus failing probe). Check `lsmod | grep snd_bcm2835; aplay -l`.

## 5. Best mechanism: blacklist vs install /bin/false vs DT, and initramfs

### Takeaway
Use `/etc/modprobe.d/d-lite-blacklist.conf` with `blacklist <name>` lines. That is enough here, because these modules are loaded only by udev modalias, and `blacklist` blocks alias-based loading. Use `install <name> /bin/false` only if something loads a module by name or as a dependency. Watch out: `bcm2835_mmal_vchiq` and `vc_sm_cma` are dependencies of codec/isp/v4l2, so blacklist the leaves as well, not just the core. The modules are on the vchiq bus, not DT nodes, so DT cannot disable them, except by disabling `&vchiq` entirely with a custom overlay. For `rpi_hevc_dec` and `pisp_be` (DT platform devices on Pi 4/5), a custom overlay with `status = "disabled"` would also work, but no stock dtparam exists. Blacklisting is simpler and covers both boards in one image.

### Cited Findings
- Module object names and dependency chain: codec/ISP `select BCM2835_VCHIQ_MMAL`, which `select BCM_VC_SM_CMA`. Camera selects MMAL. — [vc04_services Kconfig files](https://github.com/raspberrypi/linux/tree/rpi-6.12.y/drivers/staging/vc04_services)
- vchiq child devices are created in code, not from DT (`vchiq_device_register(&pdev->dev, "...")`). The overlays tree has no vchiq- or hevc-disable overlay (tree listing of `arch/arm/boot/dts/overlays`, 6.12). — [vchiq_arm.c](https://github.com/raspberrypi/linux/blob/rpi-6.12.y/drivers/staging/vc04_services/interface/vchiq_arm/vchiq_arm.c), [overlays dir](https://github.com/raspberrypi/linux/tree/rpi-6.12.y/arch/arm/boot/dts/overlays)
- Blacklisting stops only automatic loading. A module can still be loaded by hand (general modprobe.d behavior, noted in search summaries). DietPi and the felsqualle write-up both use plain `blacklist` lines in `/etc/modprobe.d/`. — [DietPi #4203](https://github.com/MichaIng/DietPi/issues/4203), [felsqualle.com](https://felsqualle.com/posts/2025/07/bts3-removing-unwanted-modules-for-headless-pi-zero/)

### Inferences
- Suggested file (all boards, one image):
  ```
  # /etc/modprobe.d/d-lite-blacklist.conf
  blacklist bcm2835_codec
  blacklist bcm2835_isp
  blacklist bcm2835_v4l2
  blacklist bcm2835_mmal_vchiq
  blacklist vc_sm_cma
  blacklist snd_bcm2835
  blacklist rpi_hevc_dec
  blacklist pisp_be
  ```
  `vc_sm_cma` has its own modalias (`vchiq:vcsm-cma`), so it would load even with no consumers. Blacklist it explicitly.
- initramfs: Raspberry Pi OS bookworm/trixie boots with an initramfs (`auto_initramfs=1`). These multimedia modules are not needed to mount root, so they are unlikely to be inside it. initramfs-tools copies `/etc/modprobe.d` into the image, so run `update-initramfs -u` (or let pi-gen regenerate it after the file is added) to keep the two consistent. In pi-gen, drop the file in a stage before the kernel/initramfs is built, or re-run the hook. Not verified on a trixie image.
- With a read-only root, the blacklist file lives in the image (`/etc`), which is good: no runtime writes.
- Do not blacklist `bcm2835_unicam` / `rp1_cfe` / `imx*` (not loaded with `camera_auto_detect=0`), and never `vc4`, `v3d`, `drm_*`, `cec`.

### Gaps
- Did not confirm what trixie's initramfs contains for Pi kernels (`lsinitramfs /boot/initrd.img-*` on the test Pi will show it).

## 6. WPE WebKit / GStreamer and V4L2 decoders; side effects for a non-video page

### Takeaway
GStreamer's v4l2 plugins enumerate `/dev/video*` and `/dev/media*` while building the plugin registry. They register `v4l2h264dec` (bcm2835-codec) and stateless `v4l2sl*dec` (HEVC) elements only if those devices exist. Without the devices they register nothing and GStreamer falls back to software or reports codecs unsupported. A non-video DAKboard page loses nothing. If anything, startup is faster when the registry is rebuilt each boot (the cache is in RAM on this image) because there are fewer devices to probe.

### Cited Findings
- gst-plugins-good v4l2: `gst_v4l2_probe_and_register` runs at plugin init (when built with probing enabled), creating per-device codec elements. — [gstv4l2.c](https://cgit.freedesktop.org/gstreamer/gst-plugins-good/tree/sys/v4l2/gstv4l2.c)
- gst-plugins-bad v4l2codecs (stateless) checks each media device's pixel formats and registers H.264/H.265/VP8 decoders accordingly. — [v4l2codecs plugin.c (Debian 1.26.10)](https://sources.debian.org/src/gst-plugins-bad1.0/1.26.10-2/sys/v4l2codecs/plugin.c), [v4l2codecs docs](https://gstreamer.freedesktop.org/documentation/v4l2codecs/index.html)
- The registry is cached in `~/.cache/gstreamer-1.0/registry.<arch>.bin`; device scanning happens when the registry is (re)built. — [GNOME bugzilla 621289](https://bugzilla.gnome.org/show_bug.cgi?id=621289), [NVIDIA forum](https://forums.developer.nvidia.com/t/unable-find-avdec-h264-after-intsalled-gstreamer-plug-ins-into-jetson-agx-orin/226575.md)
- Hardware H.264 decode on Pi via GStreamer needs `bcm2835_codec.ko`. — [UxPlay wiki](https://github.com/FDH2/UxPlay/wiki/Gstreamer-Video4Linux2-plugin-patches)

### Inferences
- If the DAKboard page has a video or camera widget, playback will fall back to software decode (slow on a Zero 2 W) or fail. Also, with `gpu_mem=16` the firmware codecs are gone anyway, so the blacklist adds no extra loss once gpu_mem=16 is chosen. Video is out of scope for v1 per the plan.
- WebKit loads GStreamer lazily for media and may query capabilities on pages that call `canPlayType`/MSE. With no V4L2 devices those queries just report software-only support. No crash path was found.

### Gaps
- No source confirms whether WPE (2.4x/2.50 on trixie) initializes GStreamer at WebProcess start, and therefore triggers a registry scan, for a page without media. Check on device: set `GST_DEBUG=GST_REGISTRY:4` in the Cog unit's environment and look for a scan, or check whether `~/.cache/gstreamer-1.0` appears.

## 7. Reports of blacklisting on Bookworm/Trixie, and measured savings

### Takeaway
Blacklisting `bcm2835_codec`, `bcm2835_isp`, `bcm2835_v4l2` and `snd_bcm2835` is common practice (DietPi, headless Zero 2 W guides) with no reported breakage outside camera/video use. No source gives per-module RAM savings.

### Cited Findings
- DietPi disables the camera stack by blacklisting `bcm2835_codec`, `bcm2835_v4l2`, `bcm2835_isp`. — [DietPi #4203](https://github.com/MichaIng/DietPi/issues/4203)
- Headless Zero 2 W (2025) blacklists `bcm2835_codec`, `bcm2835_isp`, `snd_bcm2835` among others and ends at 83 MB used. No baseline is given. — [felsqualle.com](https://felsqualle.com/posts/2025/07/bts3-removing-unwanted-modules-for-headless-pi-zero/)
- Kernel 6.12.20 broke `bcm2835-v4l2` for cameras (2025). This only matters to camera users and shows the staging drivers churn. — [raspberrypi/linux #6753](https://github.com/raspberrypi/linux/issues/6753)

### Inferences
- Risk is low for this kiosk: none of the blacklisted modules serves KMS, CEC, vcgencmd, Wi-Fi or HDMI audio. The main risk is a future kernel renaming a module, which would make a blacklist line silently stop matching. Add an image test that asserts `lsmod` contains none of these names after boot.

### Gaps
- No measured RAM or boot-time delta from a trixie Zero 2 W with only these modules blacklisted. This must be measured on the test device.
