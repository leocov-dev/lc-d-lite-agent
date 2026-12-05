// Package nm drives NetworkManager for the setup AP and the client Wi-Fi.
//
// Connection names:
//
//	d-lite-setup     open setup AP, ipv4.method shared on 10.42.0.1/24
//	d-lite-wifi-new  candidate client profile while it is being validated
//	d-lite-wifi      promoted client profile, autoconnect on
//
// The Wi-Fi password never appears on a command line: candidate profiles are
// written as keyfiles (0600) and loaded with `nmcli connection load`.
package nm

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"lcdcr/edge/portal/internal/atomicfile"
	"lcdcr/edge/portal/internal/uuid"
)

const (
	APConn        = "d-lite-setup"
	ClientConn    = "d-lite-wifi"
	CandidateConn = "d-lite-wifi-new"

	// APAddress is fixed: the captive DNS file applies to every NM shared
	// network, so it must always point here (Spike 5).
	APAddress = "10.42.0.1"
)

// Key management values for client profiles.
const (
	SecOpen        = "open"
	SecWPAPSK      = "wpa-psk"
	SecSAE         = "sae"
	SecUnsupported = "unsupported" // WEP, 802.1X
)

type Network struct {
	SSID     string
	Signal   int    // 0-100
	Security string // one of the Sec* constants
}

type Credentials struct {
	SSID     string
	Password string // empty for open networks
	KeyMgmt  string // SecOpen, SecWPAPSK or SecSAE
}

// WiFi is what the commissioning flow needs from NetworkManager.
type WiFi interface {
	Scan(ctx context.Context) ([]Network, error)
	StartAP(ctx context.Context, ssid string) error
	StopAP(ctx context.Context) error
	DeleteAP(ctx context.Context) error
	ConnectCandidate(ctx context.Context, c Credentials, timeout time.Duration) error
	DeleteCandidate(ctx context.Context) error
	PromoteCandidate(ctx context.Context) error
}

// Reasons for a failed client connection.
var (
	ErrNetworkNotFound = errors.New("network not found")
	ErrAuthFailed      = errors.New("wrong password or authentication failed")
)

// Runner runs a command and returns combined output.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

func ExecRunner(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

// NMCLI implements WiFi with the nmcli CLI.
type NMCLI struct {
	Iface      string // wlan0
	KeyfileDir string // /etc/NetworkManager/system-connections
	Run        Runner
}

func (n *NMCLI) nmcli(ctx context.Context, args ...string) (string, error) {
	out, err := n.Run(ctx, "nmcli", args...)
	s := strings.TrimSpace(string(out))
	if err != nil {
		return s, fmt.Errorf("nmcli %s: %w: %s", args[0]+" "+args[1], err, s)
	}
	return s, nil
}

func (n *NMCLI) Scan(ctx context.Context) ([]Network, error) {
	// Rescan works while the AP is up (Spike 5). It can fail with "scanning
	// not allowed" right after another scan; the cached list is still fine.
	n.nmcli(ctx, "device", "wifi", "rescan", "ifname", n.Iface)
	time.Sleep(3 * time.Second)
	out, err := n.nmcli(ctx, "-t", "-f", "SSID,SIGNAL,SECURITY", "device", "wifi", "list", "ifname", n.Iface, "--rescan", "no")
	if err != nil {
		return nil, err
	}
	return ParseScan(out), nil
}

func (n *NMCLI) StartAP(ctx context.Context, ssid string) error {
	n.deleteIfExists(ctx, APConn)
	if _, err := n.nmcli(ctx, "connection", "add", "type", "wifi", "ifname", n.Iface, "con-name", APConn,
		"autoconnect", "no", "ssid", ssid,
		"802-11-wireless.mode", "ap", "802-11-wireless.band", "bg",
		"ipv4.method", "shared", "ipv4.addresses", APAddress+"/24", "ipv6.method", "disabled"); err != nil {
		return err
	}
	_, err := n.nmcli(ctx, "-w", "30", "connection", "up", "id", APConn)
	return err
}

func (n *NMCLI) StopAP(ctx context.Context) error {
	_, err := n.nmcli(ctx, "connection", "down", "id", APConn)
	if err != nil && notActiveOrMissing(err) {
		return nil
	}
	return err
}

func (n *NMCLI) DeleteAP(ctx context.Context) error { return n.deleteIfExists(ctx, APConn) }

func (n *NMCLI) ConnectCandidate(ctx context.Context, c Credentials, timeout time.Duration) error {
	n.deleteIfExists(ctx, CandidateConn)
	kf, err := Keyfile(CandidateConn, uuid.NewV4(), n.Iface, c)
	if err != nil {
		return err
	}
	// Unique file name: a promoted profile keeps its file, so a later
	// commissioning run must not overwrite it.
	path := filepath.Join(n.KeyfileDir, "d-lite-wifi-"+uuid.NewV4()[:8]+".nmconnection")
	if err := atomicfile.WriteFile(path, kf, 0o600); err != nil {
		return fmt.Errorf("write keyfile: %w", err)
	}
	if _, err := n.nmcli(ctx, "connection", "load", path); err != nil {
		os.Remove(path)
		return err
	}
	secs := strconv.Itoa(int(timeout.Seconds()))
	if _, err := n.nmcli(ctx, "-w", secs, "connection", "up", "id", CandidateConn); err != nil {
		return classifyConnectError(err)
	}
	return nil
}

func (n *NMCLI) DeleteCandidate(ctx context.Context) error {
	return n.deleteIfExists(ctx, CandidateConn)
}

func (n *NMCLI) PromoteCandidate(ctx context.Context) error {
	if err := n.deleteIfExists(ctx, ClientConn); err != nil {
		return err
	}
	_, err := n.nmcli(ctx, "connection", "modify", "id", CandidateConn,
		"connection.id", ClientConn, "connection.autoconnect", "yes", "connection.autoconnect-priority", "10")
	return err
}

func (n *NMCLI) deleteIfExists(ctx context.Context, name string) error {
	_, err := n.nmcli(ctx, "connection", "delete", "id", name)
	if err != nil && notActiveOrMissing(err) {
		return nil
	}
	return err
}

func notActiveOrMissing(err error) bool {
	s := err.Error()
	return strings.Contains(s, "unknown connection") || strings.Contains(s, "not an active connection") ||
		strings.Contains(s, "no such connection") || strings.Contains(s, "cannot find")
}

func classifyConnectError(err error) error {
	s := strings.ToLower(err.Error())
	switch {
	case strings.Contains(s, "no network with ssid"), strings.Contains(s, "not found"), strings.Contains(s, "could not be found"), strings.Contains(s, "ssid-not-found"):
		return fmt.Errorf("%w: %v", ErrNetworkNotFound, err)
	case strings.Contains(s, "secrets were required"), strings.Contains(s, "no-secrets"),
		strings.Contains(s, "supplicant-disconnect"), strings.Contains(s, "802.1x supplicant"):
		return fmt.Errorf("%w: %v", ErrAuthFailed, err)
	}
	return err
}

// ParseScan parses `nmcli -t -f SSID,SIGNAL,SECURITY device wifi list`.
// Hidden networks and setup APs are dropped; duplicates keep the strongest.
func ParseScan(out string) []Network {
	best := map[string]Network{}
	var order []string
	for line := range strings.SplitSeq(out, "\n") {
		f := splitTerse(line)
		if len(f) != 3 || f[0] == "" || strings.HasPrefix(f[0], "d-lite-setup-") {
			continue
		}
		sig, _ := strconv.Atoi(f[1])
		nw := Network{SSID: f[0], Signal: sig, Security: securityFromNM(f[2])}
		prev, ok := best[nw.SSID]
		if !ok {
			order = append(order, nw.SSID)
		}
		if !ok || nw.Signal > prev.Signal {
			best[nw.SSID] = nw
		}
	}
	nets := make([]Network, 0, len(order))
	for _, s := range order {
		nets = append(nets, best[s])
	}
	// Strongest first, stable for equal signal.
	for i := 1; i < len(nets); i++ {
		for j := i; j > 0 && nets[j].Signal > nets[j-1].Signal; j-- {
			nets[j], nets[j-1] = nets[j-1], nets[j]
		}
	}
	return nets
}

// splitTerse splits nmcli terse output: ':' separates, '\' escapes.
func splitTerse(line string) []string {
	var fields []string
	var cur strings.Builder
	for i := 0; i < len(line); i++ {
		switch c := line[i]; {
		case c == '\\' && i+1 < len(line):
			i++
			cur.WriteByte(line[i])
		case c == ':':
			fields = append(fields, cur.String())
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	return append(fields, cur.String())
}

func securityFromNM(s string) string {
	s = strings.TrimSpace(s)
	switch {
	case s == "" || s == "--":
		return SecOpen
	case strings.Contains(s, "802.1X") || strings.Contains(s, "WEP"):
		return SecUnsupported
	case strings.Contains(s, "WPA3") && !strings.Contains(s, "WPA2") && !strings.Contains(s, "WPA1"):
		return SecSAE
	case strings.Contains(s, "WPA"):
		return SecWPAPSK
	case strings.Contains(s, "OWE"):
		return SecUnsupported
	}
	return SecUnsupported
}
