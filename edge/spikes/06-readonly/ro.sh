#!/bin/sh
# Spike 6: read-only root (overlayroot) plus a small writable config area.
#
# CHANGES THE SYSTEM. Needs reboots; keep the serial console attached.
#   setup     - 64 MB ext4 image /boot/firmware/kiosk-data.img mounted at /data,
#               bind mounts for NM profiles and timesyncd state, fstab lines
#               tagged "# spike06". Run while root is still writable.
#   ro-on     - raspi-config overlayfs on (installs overlayroot). Reboot after.
#   ro-off    - raspi-config overlayfs off. Reboot after.
#   undo      - (root writable) copy NM profiles back, remove fstab lines,
#               unmount, delete the image.
#   check     - report mounts, persistence markers, NM profiles, timesync state
#   mark      - write persistence markers to /etc, /home/dev, /var/log, /data
#   writes    - atomic write test on /data (python)
#   diskstats - SD card sectors written over N seconds (default 300)
#
# Usage: sudo sh ro.sh <command> [arg]

set -u
IMG=/boot/firmware/kiosk-data.img
DATA=/data
NMDIR=/etc/NetworkManager/system-connections
TSDIR=/var/lib/systemd/timesync
DIR=$(cd "$(dirname "$0")" && pwd)
R=/usr/bin/raspi-config

case "${1:-}" in
setup)
  [ "$(findmnt -no FSTYPE /)" = overlay ] && { echo "root is overlay; run ro-off first"; exit 1; }
  grep -q '# spike06' /etc/fstab && { echo "already set up"; exit 0; }
  [ -f $IMG ] || { truncate -s 64M $IMG && mkfs.ext4 -q -F -L kioskdata $IMG; }
  mkdir -p $DATA && mount -o loop,noatime $IMG $DATA
  mkdir -p $DATA/nm-connections $DATA/timesync
  cp -a $NMDIR/. $DATA/nm-connections/ 2>/dev/null
  cp -a $TSDIR/. $DATA/timesync/ 2>/dev/null
  chmod 700 $DATA/nm-connections
  chown systemd-timesync:systemd-timesync $DATA/timesync
  cat >>/etc/fstab <<EOF
$IMG $DATA ext4 loop,noatime,nofail,x-systemd.requires-mounts-for=/boot/firmware 0 2 # spike06
$DATA/nm-connections $NMDIR none bind,nofail,x-systemd.requires-mounts-for=$DATA 0 0 # spike06
$DATA/timesync $TSDIR none bind,nofail,x-systemd.requires-mounts-for=$DATA 0 0 # spike06
EOF
  umount $DATA
  systemctl daemon-reload
  echo "setup done; reboot to apply mounts"; grep spike06 /etc/fstab ;;

ro-on)  $R nonint do_overlayfs 0 2>&1 | tail -3; echo "overlay conf=$($R nonint get_overlay_conf) (0=on); reboot now" ;;
ro-off) $R nonint do_overlayfs 1 2>&1 | tail -3; echo "overlay conf=$($R nonint get_overlay_conf) (0=on); reboot now" ;;

undo)
  [ "$(findmnt -no FSTYPE /)" = overlay ] && { echo "root is overlay; run ro-off and reboot first"; exit 1; }
  if mountpoint -q $NMDIR; then tmp=$(mktemp -d); cp -a $NMDIR/. $tmp/; umount $NMDIR; cp -a $tmp/. $NMDIR/; rm -rf $tmp; fi
  if mountpoint -q $TSDIR; then tmp=$(mktemp -d); cp -a $TSDIR/. $tmp/; umount $TSDIR; cp -a $tmp/. $TSDIR/; rm -rf $tmp; fi
  mountpoint -q $DATA && umount $DATA
  sed -i '/# spike06$/d' /etc/fstab; systemctl daemon-reload
  rm -f $IMG; rmdir $DATA 2>/dev/null
  rm -f /etc/spike06-marker /home/dev/spike06-marker /var/log/spike06-marker
  echo "undone"; nmcli -t -f NAME con show ;;

check)
  echo "uptime: $(uptime -p)  boot: $(journalctl --list-boots --no-pager | tail -1 | awk '{print $1}')"
  echo "overlay conf=$($R nonint get_overlay_conf) now=$($R nonint get_overlay_now) (0=on)"
  for m in / /boot/firmware $DATA $NMDIR $TSDIR /media/root-ro /media/root-rw; do
    printf '%-40s %s\n' "$m" "$(findmnt -no SOURCE,FSTYPE,OPTIONS "$m" 2>/dev/null | cut -c1-90 || echo '-')"; done
  df -h /media/root-rw 2>/dev/null | tail -1
  for f in /etc/spike06-marker /home/dev/spike06-marker /var/log/spike06-marker $DATA/spike06-marker; do
    printf '%-32s %s\n' "$f" "$(cat "$f" 2>/dev/null || echo MISSING)"; done
  echo "NM profiles: $(nmcli -t -f NAME,FILENAME con show | tr '\n' ' ')"
  echo "timesync clock: $(stat -c %y $TSDIR/clock 2>/dev/null)  synced=$(timedatectl show -p NTPSynchronized --value)"
  echo "wlan0: $(nmcli -t -f DEVICE,STATE,CONNECTION dev | grep ^wlan0)" ;;

mark)
  for f in /etc/spike06-marker /home/dev/spike06-marker /var/log/spike06-marker $DATA/spike06-marker; do
    date -u +%FT%TZ >"$f" && echo "wrote $f"; done; sync ;;

writes) python3 "$DIR/atomic.py" $DATA/spike06-atomic ${2:-200} ;;

diskstats)
  n=${2:-300}; a=$(awk '$3=="mmcblk0"{print $10}' /proc/diskstats)
  b1=$(awk '$3=="mmcblk0p1"{print $10}' /proc/diskstats); b2=$(awk '$3=="mmcblk0p2"{print $10}' /proc/diskstats)
  sleep "$n"
  echo "SD sectors written in ${n}s: total $(( $(awk '$3=="mmcblk0"{print $10}' /proc/diskstats) - a ))" \
       "boot/p1 $(( $(awk '$3=="mmcblk0p1"{print $10}' /proc/diskstats) - b1 ))" \
       "root/p2 $(( $(awk '$3=="mmcblk0p2"{print $10}' /proc/diskstats) - b2 ))" ;;

*) sed -n '2,20p' "$0"; exit 1 ;;
esac
