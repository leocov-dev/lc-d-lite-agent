// Package sysinfo reads the device facts reported at check-in. Readers return
// a zero value where the source is missing (e.g. off-device).
package sysinfo

import (
	"net"
	"os"
	"path/filepath"
	"slices"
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

// IPAddrs lists the addresses of up interfaces, IPv4 first, then global and
// unique-local IPv6. Loopback and link-local are skipped. DAKboard links
// "View Device Settings" to the first one.
func IPAddrs() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var v4, v6 []string
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok || !n.IP.IsGlobalUnicast() {
				continue
			}
			if ip4 := n.IP.To4(); ip4 != nil {
				v4 = append(v4, ip4.String())
			} else {
				v6 = append(v6, n.IP.String())
			}
		}
	}
	return slices.Concat(v4, v6)
}

// WiFiStrength is iface's signal in dBm as text, or "N/A" when not associated.
func WiFiStrength(iface string) string {
	if v, ok := parseWireless(readFile("/proc/net/wireless"), iface); ok {
		return strconv.Itoa(v)
	}
	return "N/A"
}

func parseWireless(s, iface string) (int, bool) {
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
		if err != nil || v < -120 || v >= 0 {
			return 0, false
		}
		return int(v), true
	}
	return 0, false
}

// Model is the board model from the device tree, e.g. "Raspberry Pi Zero 2 W Rev 1.0".
func Model() string {
	return strings.TrimSpace(strings.TrimRight(readFile("/proc/device-tree/model"), "\x00"))
}

// MonitorName is the display name from the EDID of the first connected HDMI
// output, or "" if none.
func MonitorName() string {
	dirs, _ := filepath.Glob("/sys/class/drm/card*-HDMI-A-*")
	slices.Sort(dirs)
	for _, d := range dirs {
		if strings.TrimSpace(readFile(filepath.Join(d, "status"))) != "connected" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(d, "edid"))
		if err != nil {
			continue
		}
		if name := edidName(b); name != "" {
			return name
		}
	}
	return ""
}

// edidName returns the monitor name descriptor (tag 0xFC) of an EDID base
// block, falling back to the three-letter manufacturer ID.
func edidName(b []byte) string {
	if len(b) < 128 || string(b[:8]) != "\x00\xff\xff\xff\xff\xff\xff\x00" {
		return ""
	}
	for _, off := range []int{54, 72, 90, 108} {
		d := b[off : off+18]
		if d[0] == 0 && d[1] == 0 && d[3] == 0xFC {
			name, _, _ := strings.Cut(string(d[5:18]), "\n")
			if name = strings.TrimSpace(name); name != "" && printable(name) {
				return name
			}
		}
	}
	m := uint16(b[8])<<8 | uint16(b[9])
	id := []byte{byte('A' - 1 + (m>>10)&0x1f), byte('A' - 1 + (m>>5)&0x1f), byte('A' - 1 + m&0x1f)}
	if s := string(id); printable(s) && !strings.ContainsAny(s, "@[\\]^_") {
		return s
	}
	return ""
}

func printable(s string) bool {
	for _, r := range s {
		if r < 0x20 || r > 0x7e {
			return false
		}
	}
	return true
}

// Timezone is the system IANA timezone name, or "" if unknown.
func Timezone() string {
	if tz := strings.TrimSpace(readFile("/etc/timezone")); tz != "" {
		return tz
	}
	if p, err := os.Readlink("/etc/localtime"); err == nil {
		if _, tz, ok := strings.Cut(p, "zoneinfo/"); ok {
			return tz
		}
	}
	return ""
}

// Meminfo returns MemTotal and MemAvailable in MB from /proc/meminfo.
func Meminfo() (totalMB, availableMB int, ok bool) {
	return parseMeminfo(readFile("/proc/meminfo"))
}

func parseMeminfo(s string) (totalMB, availableMB int, ok bool) {
	var gotT, gotA bool
	for _, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		kb, err := strconv.Atoi(f[1])
		if err != nil {
			continue
		}
		switch f[0] {
		case "MemTotal:":
			totalMB, gotT = kb/1024, true
		case "MemAvailable:":
			availableMB, gotA = kb/1024, true
		}
	}
	return totalMB, availableMB, gotT && gotA
}

// Swap returns SwapTotal and SwapFree in MB from /proc/meminfo; total is 0
// without swap.
func Swap() (totalMB, freeMB int, ok bool) {
	return parseSwap(readFile("/proc/meminfo"))
}

func parseSwap(s string) (totalMB, freeMB int, ok bool) {
	var gotT, gotF bool
	for _, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		kb, err := strconv.Atoi(f[1])
		if err != nil {
			continue
		}
		switch f[0] {
		case "SwapTotal:":
			totalMB, gotT = kb/1024, true
		case "SwapFree:":
			freeMB, gotF = kb/1024, true
		}
	}
	return totalMB, freeMB, gotT && gotF
}

// MACSuffix is the last four hex digits of iface's MAC address, uppercase:
// the setup portal names its network d-lite-setup-<suffix>.
func MACSuffix(iface string) string {
	mac := strings.ToUpper(strings.ReplaceAll(readFile(filepath.Join("/sys/class/net", iface, "address")), ":", ""))
	if len(mac) < 4 {
		return "XXXX"
	}
	return mac[len(mac)-4:]
}
