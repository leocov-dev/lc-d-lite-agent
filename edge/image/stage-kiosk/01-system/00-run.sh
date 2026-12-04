#!/bin/bash -e
# Partitions, mounts, boot config, NetworkManager, time sync.

# fstab: BOOTDEV/ROOTDEV/DATADEV become PARTUUIDs in export-image.
if [ "${KIOSK_VARIANT}" = "prod" ]; then BOOT_RO=ro; else BOOT_RO=rw; fi
sed "s/BOOT_RO/${BOOT_RO}/" files/fstab > "${ROOTFS_DIR}/etc/fstab"
chmod 644 "${ROOTFS_DIR}/etc/fstab"

# cmdline.txt: prod gets the RAM overlay. recurse=0 keeps /data and the bind
# mounts real (plain overlayroot=tmpfs makes them RAM-only). No "resize".
EXTRA=""
if [ "${KIOSK_VARIANT}" = "prod" ]; then
	EXTRA="overlayroot=tmpfs:recurse=0 quiet loglevel=3"
fi
sed "s/ KIOSK_CMDLINE_EXTRA/${EXTRA:+ ${EXTRA}}/" files/cmdline.txt > "${ROOTFS_DIR}/boot/firmware/cmdline.txt"
chmod 644 "${ROOTFS_DIR}/boot/firmware/cmdline.txt"

# config.txt: stage1 default plus kiosk block, once.
if ! grep -q '^# --- kiosk ---' "${ROOTFS_DIR}/boot/firmware/config.txt"; then
	cat files/config-kiosk.txt >> "${ROOTFS_DIR}/boot/firmware/config.txt"
fi
# Remove options the kiosk block turns off.
sed -i -e '/^camera_auto_detect=1$/d' -e '/^display_auto_detect=1$/d' -e '/^dtparam=audio=on$/d' \
	"${ROOTFS_DIR}/boot/firmware/config.txt"

# /data skeleton. export-image moves this directory into partition 3.
install -d -m 0755 "${ROOTFS_DIR}/data"
install -d -m 0700 "${ROOTFS_DIR}/data/nm-connections"
on_chroot <<- \CHROOT
	install -d -m 0755 -o systemd-timesync -g systemd-timesync /data/timesync
	# Clock floor = build time until the first NTP sync on the device.
	install -m 0644 -o systemd-timesync -g systemd-timesync /dev/null /data/timesync/clock
	touch /data/timesync/clock
CHROOT
# Bind-mount targets on the root filesystem.
install -d -m 0700 "${ROOTFS_DIR}/etc/NetworkManager/system-connections"

# NetworkManager: keyfiles only, Wi-Fi on.
install -m 0644 files/nm-conf.d/90-kiosk.conf "${ROOTFS_DIR}/etc/NetworkManager/conf.d/90-kiosk.conf"
install -d -m 0755 "${ROOTFS_DIR}/var/lib/NetworkManager"
printf '[main]\nNetworkingEnabled=true\nWirelessEnabled=true\n' > "${ROOTFS_DIR}/var/lib/NetworkManager/NetworkManager.state"
install -d -m 0755 "${ROOTFS_DIR}/etc/NetworkManager/dnsmasq-shared.d"

# Time sync: timesyncd waits for /data; services that need a clock order After=time-sync.target.
install -D -m 0644 files/timesyncd-dropin/10-kiosk-data.conf \
	"${ROOTFS_DIR}/etc/systemd/system/systemd-timesyncd.service.d/10-kiosk-data.conf"

# Per-device machine-id kept on /data and set from the initramfs, so prod
# boots are not systemd "first boots". export-image rebuilds the initramfs.
install -D -m 0755 files/kiosk-machine-id "${ROOTFS_DIR}/etc/initramfs-tools/scripts/init-bottom/kiosk-machine-id"

# Belt and braces for any first boot (e.g. the hook failed): keep systemd's
# preset-all from enabling anything. See files/00-kiosk.preset.
install -D -m 0644 files/00-kiosk.preset "${ROOTFS_DIR}/etc/systemd/system-preset/00-kiosk.preset"

# Overlay mode: systemd-remount-fs cannot remount the overlay root; skip it.
install -D -m 0644 files/remount-fs-dropin/10-kiosk-overlay.conf \
	"${ROOTFS_DIR}/etc/systemd/system/systemd-remount-fs.service.d/10-kiosk-overlay.conf"

on_chroot <<- \CHROOT
	# No netplan YAML: its rendering breaks on a read-only root. The package
	# stays (RPi's network-manager depends on netplan.io); with /etc/netplan
	# empty its generator renders nothing and NM uses only keyfiles.
	install -d -m 0700 /etc/netplan
	find /etc/netplan -mindepth 1 -delete
	# Wi-Fi regulatory domain and rfkill unblock (raspberrypi-sys-mods).
	raspi-config nonint do_wifi_country US
	systemctl enable NetworkManager.service systemd-timesyncd.service systemd-time-wait-sync.service
	systemctl set-default multi-user.target
	# Only the 32-bit kernels are used. Headers are not needed on a kiosk.
	# dpkg-query, not apt globs: the v8 kernel is an arm64 (multiarch) package.
	PURGE="$(dpkg-query -W -f='${binary:Package} ${db:Status-Abbrev}\n' \
		'linux-image-*v8*' 'linux-headers-*' 2>/dev/null | awk '$2 ~ /^ii/ { print $1 }')"
	if [ -n "$PURGE" ]; then apt-get purge -y $PURGE; fi
	apt-get autoremove -y --purge
	if [ -z "$(dpkg-query -W -f='${binary:Package}\n' '*:arm64' 2>/dev/null)" ]; then
		dpkg --remove-architecture arm64 || true
	fi
	# Fail the build if a 64-bit kernel or headers survived.
	if dpkg-query -W -f='${binary:Package} ${db:Status-Abbrev}\n' 'linux-image-*v8*' 'linux-headers-*' 2>/dev/null | grep -q ' ii'; then
		echo "v8 kernel or headers still installed" >&2; exit 1
	fi
CHROOT
