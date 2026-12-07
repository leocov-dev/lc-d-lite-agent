# Device image (agent notes)

Human overview: [README.md](README.md). Project-wide rules: [../../AGENTS.md](../../AGENTS.md). Design inputs in `.plan/zero-w-spike-results.md` (Spikes 6, 7).

## Build

- `build.sh dev|prod` clones pi-gen into `$DLITE_IMAGE_WORK` (default `~/.cache/lc-display-cast-relay/image`) at a pinned commit, applies `patches/pi-gen.patch`, copies `stage-d-lite/` in, builds the portal and agent (`make -C ../portal build-arm`, `make -C ../agent build-arm`), writes a pi-gen config from `config/common` + `config/<variant>`, runs pi-gen's `build-docker.sh`, then moves the image, `.info`, `.os.json` and build logs to `dist/image/<variant>/` (repo root, gitignored; replaced each run).
- Work dir is outside the repo: the repo is on iCloud and its path has a space, which pi-gen rejects.
- Stages: `stage0 stage1 stage-d-lite`. stage2 (Lite) is skipped; `stage-d-lite` adds only what the device needs.
- `patches/pi-gen.patch`: (1) third partition for `/data`; (2) `run_linux32` helper used by `bootstrap` and `on_chroot`, which skips `setarch linux32` when the kernel rejects it (colima on Apple silicon has no AArch32; qemu-arm does not need it). (3) disables `userconfig.service` (userconf-pi, installed by pi-gen's export stage after our stage) when `DISABLE_FIRST_BOOT_USER_RENAME=1`; otherwise it fails every boot (exit 127) and leaves the system `degraded`. (4) root partition spare space from `ROOT_SPARE_MB` (pi-gen fixes it at 200 MB). (5) `Acquire::Retries "10"` in `/etc/apt/apt.conf.d/80-retries` (stage0; stays in the image for the weekly update): raspbian.raspberrypi.com drops connections and failed whole builds. Regenerate the patch with `git diff -- export-image scripts stage0` in the pi-gen checkout.
- On an arm64 Mac pi-gen uses a native arm64 container and registers its own `qemu-arm` binfmt (privileged). Nothing to install in colima. Slow: everything armhf runs under qemu.
- The config file holds the dev password (`PI_PASSWORD` from repo-root `.env`) and is kept outside the Docker build context, mounted read-only, deleted on exit. Never print it.
- Dev SSH key: `DLITE_SSH_PUBKEY` or `~/.ssh/id_ed25519.pub`.
- Bump `PI_GEN_COMMIT` deliberately; re-check the patch applies.
- A failed run leaves container `lcdcr-pigen-<variant>` behind. `CONTINUE=1 ./build.sh <variant>` reuses its work volume, skips `SKIP_STAGES` (default `stage0 stage1`), and rebuilds the rest with `CLEAN=1` from the previous stage's rootfs. Use it while fixing `stage-d-lite` or export failures. A plain run deletes the old container and starts clean.
- Log: `./build.sh dev > ~/.cache/lc-display-cast-relay/image/build-dev.log 2>&1`. Progress is `Begin /pi-gen/...` lines; failure is `Build failed`. Full build ~30–60 min (colima 4 CPU / 6 GB).

## Layout

| Part | FS | Size | Mount |
|---|---|---|---|
| p1 | FAT32 `bootfs` | 512 MB | `/boot/firmware`, `ro` in prod, `rw` in dev |
| p2 | ext4 `rootfs` | content + ~20% + `ROOT_SPARE_MB` (600 MB, for weekly updates) | `/`, lower layer of overlayroot in prod |
| p3 | ext4 `d-lite-data` | 64 MB | `/data`, `noatime,nodev,nosuid,noexec` |

- Fixed sizes, no first-boot resize (`rpi-resize` masked, no `resize` in cmdline). Rest of the card is unallocated, left for a future A/B root.
- p3 is made by the patched `export-image/prerun.sh` from the rootfs `/data` directory (`DATA_PART_SIZE_MB`, `DATA_PART_LABEL`). fstab uses PARTUUID (`DATADEV` → `<diskid>-03`).
- `/data` skeleton: `nm-connections/` (0700), `timesync/clock` (owned by systemd-timesync, mtime = build time). The portal creates `device.json`, `identity/`, `provisioning/`.
- Bind mounts: `/data/nm-connections` → `/etc/NetworkManager/system-connections`, `/data/timesync` → `/var/lib/systemd/timesync`.
- `/tmp` tmpfs 64 MB. `/run` tmpfs (systemd). Journal volatile in prod; everything else written outside `/data` lands in the overlay's RAM upper layer.

## Overlay

- Prod cmdline: `overlayroot=tmpfs:recurse=0`. `recurse=0` is required; plain `overlayroot=tmpfs` makes `/data` RAM-only.
- Dev: no overlay by default. Both variants ship `d-lite-overlay on|off|status`, which edits `/boot/firmware/cmdline.txt` directly (raspi-config cannot undo `:recurse=0`). Reboot to apply.
- overlayroot is installed in both variants; export-image regenerates the initramfs for all kernels (v6, v7, v8).

## Boot config

- `config.txt`: stage1 default plus a `# --- D-Lite ---` block: `arm_64bit=0`, `enable_uart=1`, `gpu_mem_512=16` (512 MB boards: cut-down firmware, ~48 MB more for Linux; KMS and CEC do not need firmware memory; 1 GB+ boards keep the default, Pi 5 ignores it; not yet verified on hardware), HDMI hotplug, camera/DSI/audio off; then per-board sections: `[pi0]`, `[pi3]` `dtoverlay=disable-bt` (serial console on PL011, no Bluetooth), `[pi4]` `arm_64bit=1` + `disable-bt`, `[pi5]` `arm_64bit=1` + `disable-bt-pi5`.
- `cmdline.txt`: serial + tty1 console, `cfg80211.ieee80211_regdom=US`, `video=HDMI-A-1:1920x1080@60D` (KMS fallback only when there is no EDID; the agent picks the mode), `consoleblank=0`, `vt.global_cursor_default=0`. `config.txt` keeps `hdmi_force_hotplug=1`, no `hdmi_group`/`hdmi_mode`.
- One image for Zero W, Zero 2 W, Pi 3, Pi 4, Pi 5. Userland 32-bit (armhf) everywhere. Kernels: `linux-image-rpi-v6` (Zero W), `-v7` (Zero 2 W, Pi 3; 32-bit kernel uses less memory), `-v8` (Pi 4, Pi 5; arm64 multiarch package, as in stock Raspberry Pi OS 32-bit: trixie has no 32-bit Pi 4 kernel and Pi 5 has none). `2712` (16K pages, cannot run armhf) and all headers purged. The build fails if v6, v7 or v8 is missing. Only the Zero 2 W is hardware-tested; Pi 4/5 open question: which DRM card Cog picks (v3d and vc4 are separate cards there).

## Services

- Enabled: NetworkManager, systemd-timesyncd (drop-in `RequiresMountsFor=/var/lib/systemd/timesync`), systemd-time-wait-sync, d-lite-portal, d-lite-agent.service (`stage-d-lite/05-agent`, static Go binary from `edge/agent`; starts at boot, shows setup instructions on the display until `/data/provisioning/complete` exists, then links and runs the management portal on :80). `05-agent` also creates the system user `d-lite-display` (groups video, render, input; home `/run/d-lite/browser/home`, nologin) that Cog runs as. Login prompt: `/etc/issue.d/d-lite.issue` is a symlink to `/run/d-lite/issue`, written by the agent; Raspberry Pi OS `IP.issue` removed; tmpfiles creates `/run/agetty.reload`. Packages added in `00-packages`: `cog`, `libgles2` (Cog dlopens it without depending on it; missing, Cog aborts at start), `v4l-utils` (cec-ctl), `fonts-dejavu-core`.
- Masked: lightdm, accounts-daemon, avahi, bluetooth, hciuart, packagekit, udisks2, rpcbind, nfs-blkmap, cloud-init*, cron, apt-daily*, man-db.timer, logrotate.timer, dpkg-db-backup.timer (both run inside `d-lite-update apply` instead, while the root is writable), e2scrub*, fstrim.timer, rpi-resize*, dphys-swapfile, rpi-eeprom-update, ModemManager (pulled in by network-manager; no modem). Masking a unit that is not installed is harmless.
- `systemd-remount-fs` drop-in: skipped when `/media/root-ro` is a mount point (overlay on). It cannot remount overlayroot's `/` ("No changes allowed in reconfigure") and would leave the system degraded.
- NetworkManager: `wifi.scan-rand-mac-address=no`, so wlan0 shows its real MAC while scanning. The portal reads it at start for the `d-lite-setup-XXXX` suffix; with randomisation the SSID changed every boot.
- NetworkManager: keyfile plugin only, Wi-Fi enabled in `NetworkManager.state`. `netplan.io` stays installed (RPi's `network-manager` depends on it; purging it removes NM) but `/etc/netplan` is empty, so its generator renders nothing.
- zram swap, no swap file: `systemd-zram-generator`, `/etc/systemd/zram-generator.conf` (`min(ram / 3, 2048)` MiB (~157 MB on a 512 MB board: about what the browser keeps idle; larger only thrashes), zstd, priority 100), `/etc/sysctl.d/90-d-lite-zram.conf` (`vm.swappiness=100`, `vm.page-cluster=0`). Generated into `/run` at boot, so it works on the read-only root. The agent restarts Cog when swap is under 25 % free (MemAvailable does not count swap). Not yet measured on hardware: compression ratio, CPU, the right thresholds.
- Blacklisted (`/etc/modprobe.d/d-lite-blacklist.conf`): `vc_sm_cma bcm2835_mmal_vchiq bcm2835_codec bcm2835_isp bcm2835_v4l2 snd_bcm2835 rpi_hevc_dec pisp_be` (camera, codecs, analogue audio; vchiq itself is built in and loads them on every Pi up to 4 regardless of config.txt). Keep `vc4`, `v3d`, `drm*`, `cec`. A kernel rename would silently bring one back: check `lsmod` after kernel updates.
- Research behind gpu_mem, the blacklist, zram, the timers and the browser cache: `.plan/research/pi-image-memory-trimming.md` (2026-12-07; source notes beside it).
- Machine-id: initramfs hook `d-lite-machine-id` (`/etc/initramfs-tools/scripts/init-bottom/`, runs after overlayroot) mounts `/data` (root PARTUUID with `-03`), takes `/data/machine-id`, else a valid ID already in the root (dev, or prod booted with `d-lite-overlay off`), else a new random one; saves it atomically to `/data/machine-id` (0444) and writes the new root's `/etc/machine-id` (remounting a read-only root rw briefly). So prod boots are not systemd first boots and the ID is stable per card. Deleting `/data/machine-id` gives a new ID next boot; no other reset. Its mtime is 1970 (no clock in the initramfs). Verified on the Zero 2 W 2026-11-29 (hook hot-installed): ID created on first boot, unchanged after reboot, no "Detected first boot".
- Presets: `/etc/systemd/system-preset/00-d-lite.preset` is `disable *`, a fallback for any first boot (empty machine-id, e.g. if the hook fails): systemd then runs `preset-all` (enable-only), which before the hook enabled systemd-networkd, networkd-wait-online, ssh.socket, rsync, paxctld and userconfig on every prod boot (seen on hardware). Enable units explicitly in the stage scripts, never via presets.

## Owner access (both variants)

Home OSS project: the owner must be able to get in, debug and maintain the Pi. Do not lock it down without asking.

- User `admin` (sudo, adm, netdev, video, systemd-journal). Tools: `openssh-server sudo less curl htop strace`.
- Console and serial login with a password. Prod default `admin` / `d-lite` (published; `DLITE_DEFAULT_PASSWORD` overrides at build). Dev uses `PI_PASSWORD` from `.env`.
- `d-lite-admin-password.service` (before getty and ssh): if `/data/admin/password-hash` holds a crypt(3) hash (`$...`), `usermod -p` applies it each boot (in prod the change lives in the RAM overlay, so it is reapplied every boot). Written by the setup portal (required field) and the management portal (`d-lite-agent`), which also restart this unit to apply it at once.
- SSH: key-only, `AllowUsers admin`, root login off (`/etc/ssh/sshd_config.d/90-d-lite.conf`). Authorized keys: `~/.ssh/authorized_keys` and `/data/ssh/authorized_keys` (written by the setup portal's optional SSH key field and the management portal's SSH keys section). Without a key nobody can log in over SSH. SSH can be turned off on the settings page: `/data/ssh/disabled` exists, the agent runs `systemctl stop ssh.service`, and the drop-in `ssh.service.d/20-d-lite-off.conf` (`ConditionPathExists=!/data/ssh/disabled`) keeps it off at boot. On by default.
- Host key: `/data/ssh/ssh_host_ed25519_key`, made on first boot by `d-lite-ssh-keygen.service`, so the fingerprint survives reboots and the read-only root. None in the image. `sshswitch`, `regenerate_ssh_host_keys` and Debian's `sshd-keygen` masked (transient machine-id in prod makes every boot a first boot).
- `sudo d-lite-overlay off` + reboot makes the prod root writable for maintenance (e.g. `apt upgrade`); `on` + reboot restores read-only.

## Updates

Weekly `apt` upgrade, keeping the SD card read-only the rest of the week (A/B image updates are a future feature). Schedule in the agent's settings (`updates_off`, `update_day` 0–6, `update_time`; default on, Sunday 03:00 local); `d-lite-agent` (`internal/update`) runs `systemctl start --no-block d-lite-update.service` when due (clock synced, setup done, no run in the last 20 h).

- `d-lite-update start` (`d-lite-update.service`): writes `/data/update/pending` (`restore=on|off attempts=N`), stops the agent. Overlay on: `d-lite-overlay off`, reboot. Overlay already off (dev, maintenance): runs `apply` in place.
- `d-lite-update apply` (`d-lite-update-apply.service`, enabled, `ConditionPathExists=/data/update/pending`): `d-lite-agent.service` has `ConditionPathExists=!/data/update/pending`, so the display shows the console. Waits up to 5 min for `nm-online` and NTP sync; remounts `/boot/firmware` rw; apt lists on a 128 MB tmpfs; `dpkg --configure -a`, `apt-get update`, `--with-new-pkgs upgrade` (confold), `autoremove --purge`, `clean`. Then `d-lite-overlay on` if it was on, writes `/data/update/last.json` (`time`, `result` ok/failed/no network, `upgraded`) and `last.log`, removes `pending`, reboots.
- Progress on the display: the script writes each step to `/run/d-lite/issue` (the login prompt message) and runs `agetty --reload`.
- Failure handling: both units `TimeoutStartSec=2h`, `FailureAction=reboot`; pending survives, so the next boot retries; after 3 attempts the overlay goes back on and the result is `failed`. A power cut mid-`dpkg` is repaired by `dpkg --configure -a` on the retry. No rollback.
- Raspbian has no separate security suite: this is a full upgrade of trixie. Purged packages (2712 kernel, headers) are not reinstalled.
- Not yet run on hardware.

## CI

Releases: pushing a tag `vMAJOR.MINOR.PATCH` runs `.github/workflows/release.yml`. Job `version` checks the tag (semver, minor at most 99, since DAKboard gets `MAJOR.MM`), `image.yml` builds with `VERSION`, then job `release` creates a **draft** release on the tag with `.img.xz`, `SHA256SUMS`, `.info` and generated notes. The owner picks the version and publishes the draft. A failed build leaves the tag without a release: delete the tag and push it again to retry.

`.github/workflows/image.yml` (ubuntu-24.04, x86; `workflow_call` from release.yml or manual `workflow_dispatch` with an optional version): frees runner disk, registers qemu (pi-gen also registers its own static qemu-arm in its privileged container), runs agent and portal tests, `build.sh prod` with `DLITE_IMAGE_WORK` in the runner temp dir, `xz -T0 -6`, `SHA256SUMS`, Actions artifact `d-lite-prod-image` (3 days from release.yml, 14 manual). Release assets are limited to 2 GiB per file (the compressed image is well under). The repo is private: release downloads need a GitHub login until it is public or the files move elsewhere. First release v0.1.0 built and published 2026-12-06.

## Variants

- Dev: overlay off, `/boot/firmware` rw, build-time SSH key (`DLITE_SSH_PUBKEY` or `~/.ssh/id_ed25519.pub`) in `~admin/.ssh`, passwordless sudo, persistent debug journal.
- Prod: overlay on, `/boot/firmware` ro, sudo asks for the password, journal in RAM, `quiet loglevel=3`.

## Open

- Recovery (decided, not built): no button or outage timer. At power-up a commissioned device that cannot join its saved network within the boot join window starts the portal with `-force` and keeps watching for the saved network. Full wipe is reflashing.
