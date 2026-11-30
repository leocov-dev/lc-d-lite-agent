#!/bin/sh
# Spike 7: clock and TLS with no RTC.
#
# CHANGES THE SYSTEM (badclock, ntpblock): stops systemd-timesyncd, sets the
# clock back, and (ntpblock) adds nftables table "spike07" dropping NTP.
# Undo: sudo sh run.sh undo   (removes the table, restarts timesyncd, waits for sync)
#
# Usage: sudo sh run.sh {info|badclock|ntpblock|undo} [https-url]

set -u
URL=${2:-https://example.com/}
HOST=$(echo "$URL" | sed -E 's#https?://([^/]+).*#\1#')

synced() { [ "$(timedatectl show -p NTPSynchronized --value)" = yes ]; }
wait_sync() { # wait_sync <timeout-s>; prints seconds taken
  i=0; while [ $i -lt "$1" ]; do synced && { echo "$i"; return 0; }; sleep 1; i=$((i + 1)); done; echo "timeout"; return 1; }
tls() { curl -sS -o /dev/null -m 10 -w "http %{http_code}" "$URL" 2>&1 | head -c 160; echo; }
http_date() { curl -sSk -I -m 10 "$URL" 2>/dev/null | awk -F': ' 'tolower($1)=="date"{print $2}' | tr -d '\r'; }
set_back() { systemctl stop systemd-timesyncd; date -s "$1" >/dev/null; echo "clock set to $(date -u +%FT%TZ)"; }

case "${1:-}" in
info)
  echo "now: $(date -u +%FT%TZ) synced=$(timedatectl show -p NTPSynchronized --value)"
  echo "saved clock file: $(stat -c %y /var/lib/systemd/timesync/clock 2>/dev/null)"
  echo "tls to $HOST: $(tls)" ;;

badclock)
  # 1. Clock far in the past: TLS must fail. 2. Restart timesyncd: time to recover.
  set_back "2020-01-01 00:00:00 UTC"
  echo "tls with 2020 clock: $(tls)"
  echo "server Date header (unverified TLS): $(http_date)"
  systemctl start systemd-timesyncd
  echo "timesyncd restarted; sync after: $(wait_sync 120) s"
  echo "now: $(date -u +%FT%TZ)"
  echo "tls after sync: $(tls)" ;;

ntpblock)
  # NTP blocked by the network: confirm no sync, then try the HTTPS Date fallback.
  nft add table inet spike07
  nft add chain inet spike07 out '{ type filter hook output priority 0; }'
  nft add rule inet spike07 out udp dport 123 drop
  set_back "2020-01-01 00:00:00 UTC"
  systemctl start systemd-timesyncd
  echo "NTP blocked; sync within 60 s: $(wait_sync 60)"
  d=$(http_date); echo "fallback Date header: $d"
  [ -n "$d" ] && date -s "$d" >/dev/null && echo "clock set from Date: $(date -u +%FT%TZ)"
  echo "tls after fallback: $(tls)"
  echo "leave blocked for undo" ;;

undo)
  nft delete table inet spike07 2>/dev/null
  systemctl restart systemd-timesyncd
  echo "sync after: $(wait_sync 120) s"; echo "now: $(date -u +%FT%TZ)"; echo "tls: $(tls)" ;;

*) sed -n '2,10p' "$0"; exit 1 ;;
esac
