#!/bin/bash -e
# Device agent. build.sh copies the ARMv6 binary and unit into files/.
# The unit's ConditionPathExists=/data/provisioning/complete keeps it off
# until commissioning finishes. Static Go binary: no runtime packages needed.

install -m 0755 files/kiosk-agent "${ROOTFS_DIR}/usr/local/bin/kiosk-agent"
install -m 0644 files/kiosk-agent.service "${ROOTFS_DIR}/etc/systemd/system/kiosk-agent.service"
on_chroot <<- \CHROOT
	systemctl enable kiosk-agent.service
CHROOT
