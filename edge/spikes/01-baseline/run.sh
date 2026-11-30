#!/bin/sh
# Spike 1: baseline inventory. Read-only; changes nothing on the device.
# Usage: ssh dev@<pi> 'sh -s' < edge/spikes/01-baseline/run.sh

section() { printf '\n## %s\n' "$1"; }

section "Board"
tr -d '\0' </proc/device-tree/model; echo
grep -m1 -E '^(Revision|Serial)' /proc/cpuinfo | sed 's/Serial.*/Serial: (redacted)/'
echo "cores: $(nproc)"

section "OS"
. /etc/os-release && echo "$PRETTY_NAME"
cat /etc/rpi-issue 2>/dev/null | head -2
uname -srm
echo "dpkg arch: $(dpkg --print-architecture)"
echo "default target: $(systemctl get-default)"

section "Firmware"
vcgencmd version 2>/dev/null | tr '\n' ' '; echo
echo "gpu mem: $(vcgencmd get_mem gpu 2>/dev/null)"

section "Memory"
free -m

section "Health"
vcgencmd measure_temp 2>/dev/null
vcgencmd get_throttled 2>/dev/null

section "Boot"
systemd-analyze 2>/dev/null | head -1
systemd-analyze blame 2>/dev/null | head -15

section "Services (running)"
systemctl list-units --type=service --state=running --no-legend --plain | awk '{print $1}'

section "Network stack"
echo "NetworkManager: $(nmcli --version | awk '{print $NF}') ($(systemctl is-active NetworkManager))"
for s in dhcpcd wpa_supplicant systemd-networkd; do echo "$s: $(systemctl is-active $s 2>/dev/null)"; done
echo "netplan: $(command -v netplan >/dev/null && echo installed || echo absent)"
ls /etc/netplan/ 2>/dev/null
nmcli -t -f NAME,TYPE,FILENAME connection show 2>/dev/null

section "Toolchain targets"
ldd --version | head -1
ls /usr/lib/arm-linux-gnueabihf/ | grep -E '^libstdc\+\+\.so\.6\.' || true
for p in libpng16-16t64 libpng16-16 libcurl4t64 libcurl4 libssl3t64 libssl3 libmosquitto1 libdrm2; do
  v=$(dpkg-query -W -f='${db:Status-Status} ${Version}' "$p" 2>/dev/null) || continue
  case "$v" in installed*) echo "$p ${v#installed }";; esac
done
readelf -A /bin/ls 2>/dev/null | grep -E 'Tag_CPU_arch:|Tag_FP_arch:|Tag_ABI_VFP_args'

section "Storage"
for m in / /boot/firmware; do findmnt -no SOURCE,TARGET,FSTYPE,OPTIONS "$m"; done
lsblk -o NAME,SIZE,FSTYPE,MOUNTPOINT
