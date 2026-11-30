#!/bin/sh
# Spike 5: NetworkManager setup AP, captive DNS, and AP <-> client switching.
#
# CHANGES THE SYSTEM. Run as root over the serial console (Wi-Fi drops).
#   - NM connection "kiosk-setup" (open AP, ipv4.method shared, autoconnect off)
#   - /etc/NetworkManager/dnsmasq-shared.d/spike05-captive.conf (all DNS -> AP IP)
#   - transient systemd unit spike05-portal (python HTTP server on :80)
#   - NM connection "spike05-bogus" (only during `fail`)
# Undo everything: sudo sh ap.sh undo
#
# Usage: sudo sh ap.sh {scan|up|status|clients|down|fail|concurrent|undo} [client-profile]

set -u
AP=kiosk-setup
IFACE=wlan0
CLIENT=${2:-HomeNet}
DIR=$(cd "$(dirname "$0")" && pwd)
DNSCONF=/etc/NetworkManager/dnsmasq-shared.d/spike05-captive.conf
SUFFIX=$(tr -d ':' </sys/class/net/$IFACE/address | tail -c 5 | tr a-f A-F)
SSID="Kiosk-Setup-$SUFFIX"

now() { date +%s.%N; }
elapsed() { awk -v a="$1" -v b="$(now)" 'BEGIN{printf "%.1f s", b-a}'; }
state() { nmcli -t -f DEVICE,STATE,CONNECTION dev | grep "^$IFACE:"; }

wait_state() { # wait_state <connection> <timeout-s>
  t=0; while [ $t -lt "$2" ]; do
    nmcli -t -f GENERAL.STATE,GENERAL.CONNECTION dev show $IFACE | tr '\n' ' ' | grep -q "100 (connected).*$1" && return 0
    sleep 0.5; t=$((t + 1)); done; return 1; }

case "${1:-}" in
scan)
  t0=$(now); nmcli dev wifi rescan ifname $IFACE 2>&1; sleep 3
  nmcli -f SSID,SIGNAL,SECURITY,CHAN dev wifi list ifname $IFACE | awk 'NR==1||$1!="--"' | head -15
  echo "scan: $(elapsed $t0)"; state ;;

up)
  ip=10.42.0.1
  [ -f "$DNSCONF" ] || printf '# spike05: resolve every name to the AP for captive-portal detection\naddress=/#/%s\n' $ip >"$DNSCONF"
  nmcli -t -f NAME con show | grep -qx $AP || nmcli con add type wifi ifname $IFACE con-name $AP autoconnect no \
    ssid "$SSID" 802-11-wireless.mode ap 802-11-wireless.band bg ipv4.method shared ipv4.addresses $ip/24 ipv6.method disabled >/dev/null
  systemctl is-active -q spike05-portal || systemd-run -q --unit=spike05-portal python3 "$DIR/portal.py" 80
  echo "before: $(state)"
  t0=$(now); nmcli con up $AP >/dev/null 2>&1
  if wait_state $AP 60; then echo "AP up: $SSID in $(elapsed $t0)"; else echo "AP FAILED after $(elapsed $t0)"; fi
  state ;;

status)
  state; nmcli -f GENERAL.CONNECTION,IP4.ADDRESS dev show $IFACE
  echo "dnsmasq: $(pgrep -af 'dnsmasq.*NetworkManager' | head -1 | cut -c1-120)"
  echo "portal: $(systemctl is-active spike05-portal)"
  python3 "$DIR/dnsq.py" 10.42.0.1 captive.apple.com connectivitycheck.gstatic.com example.com
  curl -s -m 3 -o /dev/null -w "portal http: %{http_code}\n" http://10.42.0.1/hotspot-detect.html ;;

clients)
  echo "leases:"; cat /var/lib/NetworkManager/dnsmasq-$IFACE.leases 2>/dev/null || echo "(none)"
  echo "stations:"; /usr/sbin/iw dev $IFACE station dump | grep -E '^Station|signal:|connected time' ;;

down)
  t0=$(now); nmcli con up "$CLIENT" >/dev/null 2>&1
  if wait_state "$CLIENT" 90; then echo "client up: $CLIENT in $(elapsed $t0)"; else echo "client FAILED after $(elapsed $t0)"; fi
  state; ip -br -4 addr show $IFACE ;;

fail)
  # Bad replacement profile: SSID that does not exist. Then confirm the old one still works.
  nmcli con delete spike05-bogus >/dev/null 2>&1
  nmcli con add type wifi ifname $IFACE con-name spike05-bogus autoconnect no ssid spike05-no-such-net \
    wifi-sec.key-mgmt wpa-psk wifi-sec.psk 'wrong-password-123' >/dev/null
  t0=$(now); out=$(nmcli -w 45 con up spike05-bogus 2>&1); echo "bogus: rc=$? after $(elapsed $t0): $out" | tr '\n' ' '; echo
  state
  echo "saved profiles: $(nmcli -t -f NAME con show | tr '\n' ' ')"
  nmcli con delete spike05-bogus >/dev/null
  t0=$(now)
  if wait_state "$CLIENT" 60; then echo "auto-recovered to $CLIENT in $(elapsed $t0)"
  else echo "no auto-recovery in $(elapsed $t0); forcing"; nmcli con up "$CLIENT" >/dev/null 2>&1; wait_state "$CLIENT" 60 && echo "forced up"; fi
  state ;;

concurrent)
  # Driver reports managed+AP on one channel. Try a second virtual interface for the AP.
  # Uses 10.42.0.1 because the captive DNS file is shared by every NM shared-mode AP.
  ch=$(/usr/sbin/iw dev $IFACE info | awk '/channel/{print $2}')
  echo "client on channel $ch"
  /usr/sbin/iw dev $IFACE interface add uap0 type __ap 2>&1 && ip link set uap0 up 2>&1
  nmcli con add type wifi ifname uap0 con-name spike05-ap2 autoconnect no ssid "$SSID-c" \
    802-11-wireless.mode ap 802-11-wireless.band bg 802-11-wireless.channel "$ch" \
    ipv4.method shared ipv4.addresses 10.42.0.1/24 ipv6.method disabled >/dev/null 2>&1
  sleep 2; out=$(nmcli -w 30 con up spike05-ap2 2>&1); echo "ap2 up rc=$?: $out" | tr '\n' ' '; echo
  sleep 3; nmcli -t -f DEVICE,STATE,CONNECTION dev | grep -E "^($IFACE|uap0):"
  ping -c 2 -W 3 -I $IFACE 1.1.1.1 >/dev/null 2>&1 && echo "client internet: OK" || echo "client internet: FAIL"
  echo "cleanup: run undo" ;;

undo)
  systemctl stop spike05-portal 2>/dev/null
  for c in $AP spike05-bogus spike05-ap2; do nmcli con delete "$c" >/dev/null 2>&1; done
  /usr/sbin/iw dev uap0 del 2>/dev/null
  rm -f "$DNSCONF"
  nmcli con up "$CLIENT" >/dev/null 2>&1; wait_state "$CLIENT" 60
  echo "undone"; state; nmcli -t -f NAME con show ;;

*) sed -n '2,13p' "$0"; exit 1 ;;
esac
