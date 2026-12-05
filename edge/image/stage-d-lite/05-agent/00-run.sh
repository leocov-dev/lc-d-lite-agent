#!/bin/bash -e
# d-lite-agent and the browser it runs. build.sh copies the ARMv6 binary and
# unit into files/. The agent starts at boot (setup instructions on the display
# until Wi-Fi setup completes) and runs Cog as the unprivileged
# d-lite-display user.

install -m 0755 files/d-lite-agent "${ROOTFS_DIR}/usr/local/bin/d-lite-agent"
install -m 0644 files/d-lite-agent.service "${ROOTFS_DIR}/etc/systemd/system/"
# Login prompt message (setup Wi-Fi name, link code, settings address): the
# agent writes it to RAM and runs `agetty --reload`, which touches
# /run/agetty.reload; tmpfiles makes sure that file exists, so the agent's
# unit can make it writable. Raspberry Pi OS's IP.issue is replaced by ours.
install -d "${ROOTFS_DIR}/etc/issue.d"
ln -sf /run/d-lite/issue "${ROOTFS_DIR}/etc/issue.d/d-lite.issue"
rm -f "${ROOTFS_DIR}/etc/issue.d/IP.issue"
echo 'f /run/agetty.reload 0600 root root -' > "${ROOTFS_DIR}/usr/lib/tmpfiles.d/d-lite-agetty.conf"
on_chroot <<- \CHROOT
	# Browser user: DRM/KMS, GPU render node, input devices.
	if ! id d-lite-display >/dev/null 2>&1; then
		useradd --system --no-create-home --home-dir /run/d-lite/browser/home \
			--shell /usr/sbin/nologin --groups video,render,input d-lite-display
	fi
	systemctl enable d-lite-agent.service
CHROOT
