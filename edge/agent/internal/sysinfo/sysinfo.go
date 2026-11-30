// Package sysinfo reads heartbeat fields from /proc and /sys. Each reader
// returns ok=false where the source is missing (e.g. off-device).
package sysinfo

import (
	"os"
	"strconv"
	"strings"
)

func readFile(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return string(b)
}

func UptimeSeconds() int64 {
	f := strings.Fields(readFile("/proc/uptime"))
	if len(f) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(f[0], 64)
	return int64(v)
}

func MemAvailableKB() (int64, bool) {
	for line := range strings.Lines(readFile("/proc/meminfo")) {
		if rest, ok := strings.CutPrefix(line, "MemAvailable:"); ok {
			if f := strings.Fields(rest); len(f) > 0 {
				v, err := strconv.ParseInt(f[0], 10, 64)
				return v, err == nil
			}
		}
	}
	return 0, false
}

func CPUTempC() (float64, bool) {
	v, err := strconv.ParseFloat(strings.TrimSpace(readFile("/sys/class/thermal/thermal_zone0/temp")), 64)
	return v / 1000, err == nil
}

// WiFiRSSI is the signal level of iface from /proc/net/wireless, if associated.
func WiFiRSSI(iface string) (int64, bool) {
	return parseWireless(readFile("/proc/net/wireless"), iface)
}

func parseWireless(s, iface string) (int64, bool) {
	// wlan0: 0000   54.  -56.  -256 ...
	for line := range strings.Lines(s) {
		name, rest, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(name) != iface {
			continue
		}
		f := strings.Fields(rest)
		if len(f) < 3 {
			return 0, false
		}
		v, err := strconv.ParseFloat(strings.TrimSuffix(f[2], "."), 64)
		if err != nil || v < -120 || v > 0 {
			return 0, false
		}
		return int64(v), true
	}
	return 0, false
}

// TimeSynced reports whether systemd-timesyncd synchronised the clock since boot.
func TimeSynced() bool {
	_, err := os.Stat("/run/systemd/timesync/synchronized")
	return err == nil
}
