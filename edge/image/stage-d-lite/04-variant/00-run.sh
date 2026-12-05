#!/bin/bash -e
# Owner access, both variants: user admin, key-only SSH (keys from the setup
# portal on /data), console/serial password login, sudo, d-lite-overlay to
# make the root writable for maintenance.
# Dev: overlay off by default, build-time SSH key, passwordless sudo,
# persistent debug journal. Prod: overlay on, journal in RAM.

on_chroot <<- \CHROOT
	apt-get install -y --no-install-recommends openssh-server sudo less curl htop strace
CHROOT

install -m 0755 files/d-lite-overlay "${ROOTFS_DIR}/usr/local/sbin/d-lite-overlay"
install -m 0755 files/d-lite-admin-password "${ROOTFS_DIR}/usr/local/sbin/d-lite-admin-password"
# Weekly system update: d-lite-agent starts d-lite-update.service at the set
# time; d-lite-update-apply.service runs on the boot after (see AGENTS.md).
install -m 0755 files/d-lite-update "${ROOTFS_DIR}/usr/local/sbin/d-lite-update"
install -m 0644 files/d-lite-update.service files/d-lite-update-apply.service "${ROOTFS_DIR}/etc/systemd/system/"
install -m 0644 files/d-lite-admin-password.service "${ROOTFS_DIR}/etc/systemd/system/d-lite-admin-password.service"
install -m 0644 files/d-lite-ssh-keygen.service "${ROOTFS_DIR}/etc/systemd/system/d-lite-ssh-keygen.service"
install -D -m 0644 files/ssh-data.conf "${ROOTFS_DIR}/etc/systemd/system/ssh.service.d/10-d-lite-data.conf"
install -m 0644 files/ssh-off.conf "${ROOTFS_DIR}/etc/systemd/system/ssh.service.d/20-d-lite-off.conf"
install -D -m 0644 files/sshd-d-lite.conf "${ROOTFS_DIR}/etc/ssh/sshd_config.d/90-d-lite.conf"
# No host keys in the image: each card makes its own on /data.
rm -f "${ROOTFS_DIR}"/etc/ssh/ssh_host_*_key*

on_chroot <<- CHROOT
	for g in adm sudo netdev video systemd-journal; do adduser ${FIRST_USER_NAME} \$g; done
	systemctl enable ssh.service d-lite-ssh-keygen.service d-lite-admin-password.service d-lite-update-apply.service
	# Replaced by d-lite-ssh-keygen (host key on /data). These key off
	# ConditionFirstBoot, which recurs every prod boot if the
	# d-lite-machine-id initramfs hook ever fails.
	systemctl mask sshswitch.service regenerate_ssh_host_keys.service sshd-keygen.service
CHROOT

install -d -m 0755 "${ROOTFS_DIR}/etc/systemd/journald.conf.d"
if [ "${DLITE_VARIANT}" = "dev" ]; then
	install -m 0644 files/journald-dev.conf "${ROOTFS_DIR}/etc/systemd/journald.conf.d/90-d-lite.conf"
	HOME_DIR="${ROOTFS_DIR}/home/${FIRST_USER_NAME}"
	install -d -m 0700 "${HOME_DIR}/.ssh"
	printf '%s\n' "${PUBKEY_SSH_FIRST_USER}" > "${HOME_DIR}/.ssh/authorized_keys"
	chmod 0600 "${HOME_DIR}/.ssh/authorized_keys"
	printf '%s ALL=(ALL) NOPASSWD: ALL\n' "${FIRST_USER_NAME}" > "${ROOTFS_DIR}/etc/sudoers.d/010_d-lite-dev"
	chmod 0440 "${ROOTFS_DIR}/etc/sudoers.d/010_d-lite-dev"
	on_chroot <<- CHROOT
		chown -R ${FIRST_USER_NAME}:${FIRST_USER_NAME} /home/${FIRST_USER_NAME}/.ssh
	CHROOT
else
	install -m 0644 files/journald-prod.conf "${ROOTFS_DIR}/etc/systemd/journald.conf.d/90-d-lite.conf"
	rm -rf "${ROOTFS_DIR}/var/log/journal"
fi
