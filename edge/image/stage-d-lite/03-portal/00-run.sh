#!/bin/bash -e
# Setup portal. build.sh copies the ARMv6 binary and unit into files/.
# The unit's ConditionPathExists=!/data/provisioning/complete stops it once
# commissioned. It writes its captive DNS file under
# /etc/NetworkManager/dnsmasq-shared.d, which is in the RAM overlay in prod.

install -m 0755 files/d-lite-portal "${ROOTFS_DIR}/usr/local/bin/d-lite-portal"
install -m 0644 files/d-lite-portal.service "${ROOTFS_DIR}/etc/systemd/system/d-lite-portal.service"
on_chroot <<- \CHROOT
	systemctl enable d-lite-portal.service
CHROOT
