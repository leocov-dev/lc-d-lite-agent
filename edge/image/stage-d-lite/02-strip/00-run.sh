#!/bin/bash -e
# No desktop, no background jobs that write to disk or fill the RAM overlay.
# logrotate and dpkg-db-backup run in d-lite-update instead (root writable).

on_chroot <<- \CHROOT
	for unit in \
		lightdm.service accounts-daemon.service \
		avahi-daemon.service avahi-daemon.socket \
		bluetooth.service hciuart.service \
		packagekit.service udisks2.service \
		rpcbind.service rpcbind.socket nfs-blkmap.service \
		cloud-init.service cloud-init-local.service cloud-config.service cloud-final.service cloud-init-main.service cloud-init-network.service \
		cron.service \
		apt-daily.timer apt-daily-upgrade.timer apt-daily.service apt-daily-upgrade.service \
		man-db.timer logrotate.timer dpkg-db-backup.timer e2scrub_all.timer e2scrub_reap.service fstrim.timer \
		rpi-resize.service rpi-resize-swap-file.service dphys-swapfile.service \
		rpi-eeprom-update.service \
		ModemManager.service \
		; do
		systemctl mask "$unit"
	done
CHROOT
