#!/bin/bash -e
# Owner access, both variants: user admin, key-only SSH (keys from the setup
# portal on /data), console/serial password login, sudo, kiosk-overlay to
# make the root writable for maintenance.
# Dev: overlay off by default, build-time SSH key, passwordless sudo,
# persistent debug journal. Prod: overlay on, journal in RAM.

on_chroot <<- \CHROOT
	apt-get install -y --no-install-recommends openssh-server sudo less curl htop strace
CHROOT

install -m 0755 files/kiosk-overlay "${ROOTFS_DIR}/usr/local/sbin/kiosk-overlay"
install -m 0755 files/kiosk-admin-password "${ROOTFS_DIR}/usr/local/sbin/kiosk-admin-password"
install -m 0644 files/kiosk-admin-password.service "${ROOTFS_DIR}/etc/systemd/system/kiosk-admin-password.service"
install -m 0644 files/kiosk-ssh-keygen.service "${ROOTFS_DIR}/etc/systemd/system/kiosk-ssh-keygen.service"
install -D -m 0644 files/ssh-data.conf "${ROOTFS_DIR}/etc/systemd/system/ssh.service.d/10-kiosk-data.conf"
install -D -m 0644 files/sshd-kiosk.conf "${ROOTFS_DIR}/etc/ssh/sshd_config.d/90-kiosk.conf"
# No host keys in the image: each card makes its own on /data.
rm -f "${ROOTFS_DIR}"/etc/ssh/ssh_host_*_key*

on_chroot <<- CHROOT
	for g in adm sudo netdev video systemd-journal; do adduser ${FIRST_USER_NAME} \$g; done
	systemctl enable ssh.service kiosk-ssh-keygen.service kiosk-admin-password.service
	# Replaced by kiosk-ssh-keygen (host key on /data). These key off
	# ConditionFirstBoot, which recurs every prod boot if the
	# kiosk-machine-id initramfs hook ever fails.
	systemctl mask sshswitch.service regenerate_ssh_host_keys.service sshd-keygen.service
CHROOT

install -d -m 0755 "${ROOTFS_DIR}/etc/systemd/journald.conf.d"
if [ "${KIOSK_VARIANT}" = "dev" ]; then
	install -m 0644 files/journald-dev.conf "${ROOTFS_DIR}/etc/systemd/journald.conf.d/90-kiosk.conf"
	HOME_DIR="${ROOTFS_DIR}/home/${FIRST_USER_NAME}"
	install -d -m 0700 "${HOME_DIR}/.ssh"
	printf '%s\n' "${PUBKEY_SSH_FIRST_USER}" > "${HOME_DIR}/.ssh/authorized_keys"
	chmod 0600 "${HOME_DIR}/.ssh/authorized_keys"
	printf '%s ALL=(ALL) NOPASSWD: ALL\n' "${FIRST_USER_NAME}" > "${ROOTFS_DIR}/etc/sudoers.d/010_kiosk-dev"
	chmod 0440 "${ROOTFS_DIR}/etc/sudoers.d/010_kiosk-dev"
	on_chroot <<- CHROOT
		chown -R ${FIRST_USER_NAME}:${FIRST_USER_NAME} /home/${FIRST_USER_NAME}/.ssh
	CHROOT
else
	install -m 0644 files/journald-prod.conf "${ROOTFS_DIR}/etc/systemd/journald.conf.d/90-kiosk.conf"
	rm -rf "${ROOTFS_DIR}/var/log/journal"
fi
