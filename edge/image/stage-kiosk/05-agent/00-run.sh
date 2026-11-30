#!/bin/bash -e
# Device agent. build.sh copies the ARMv6 binary and unit into files/.
# kiosk-agent.path starts the service once /data/provisioning/complete
# exists: at boot, or as soon as the portal finishes commissioning.
# Static Go binary: no runtime packages needed.

install -m 0755 files/kiosk-agent "${ROOTFS_DIR}/usr/local/bin/kiosk-agent"
install -m 0644 files/kiosk-agent.service files/kiosk-agent.path "${ROOTFS_DIR}/etc/systemd/system/"
on_chroot <<- \CHROOT
	systemctl enable kiosk-agent.path
CHROOT
