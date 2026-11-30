// Command portal is the kiosk setup portal: first-boot and recovery
// commissioning over a setup Wi-Fi AP. See ../../AGENTS.md.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"lcdcr/edge/portal/internal/flow"
	"lcdcr/edge/portal/internal/nm"
	"lcdcr/edge/portal/internal/register"
	"lcdcr/edge/portal/internal/state"
	"lcdcr/edge/portal/internal/timesync"
	"lcdcr/edge/portal/internal/web"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "0.1.0-dev"

const captiveConf = "kiosk-captive.conf"

func main() {
	if err := run(); err != nil {
		slog.Error("portal exiting", "error", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		listen     = flag.String("listen", ":80", "HTTP listen address")
		dataDir    = flag.String("data-dir", "/data", "writable config partition")
		iface      = flag.String("iface", "wlan0", "Wi-Fi interface")
		keyfileDir = flag.String("nm-keyfile-dir", "/etc/NetworkManager/system-connections", "NetworkManager keyfile directory")
		dnsmasqDir = flag.String("dnsmasq-dir", "/etc/NetworkManager/dnsmasq-shared.d", "NetworkManager shared-mode dnsmasq config directory")
		hwModel    = flag.String("hardware-model", "", "override board model (raspberry-pi-zero-w | raspberry-pi-zero-2-w)")
		force      = flag.Bool("force", false, "run even if provisioning is already complete (recommissioning)")
		fakeNet    = flag.Bool("dev-fake-network", false, "DEV ONLY: fake NetworkManager and clock, for running the UI off-device")
		showVer    = flag.Bool("version", false, "print version and exit")
	)
	flag.Parse()
	if *showVer {
		fmt.Println(version)
		return nil
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	slog.SetDefault(log)

	store := &state.Store{Dir: *dataDir}
	deviceUUID, created, err := store.LoadOrCreateUUID()
	if err != nil {
		return fmt.Errorf("device identity: %w", err)
	}
	log.Info("device identity", "device_uuid", deviceUUID, "created", created, "version", version)
	if store.Complete() && !*force {
		log.Info("provisioning already complete; nothing to do")
		return nil
	}

	model := *hwModel
	if model == "" {
		model = detectModel()
	}

	var (
		wifi   nm.WiFi
		clock  timesync.Checker
		apSSID string
	)
	if *fakeNet {
		log.Warn("dev mode: fake network, nothing on this machine is changed")
		wifi = &nm.Fake{Delay: 2 * time.Second, Networks: []nm.Network{
			{SSID: "HomeNet", Signal: 80, Security: nm.SecWPAPSK},
			{SSID: "Cafe Guest", Signal: 55, Security: nm.SecOpen},
			{SSID: "Office", Signal: 40, Security: nm.SecSAE},
		}}
		clock = timesync.Always{}
		apSSID = "Kiosk-Setup-DEV0"
	} else {
		wifi = &nm.NMCLI{Iface: *iface, KeyfileDir: *keyfileDir, Run: nm.ExecRunner}
		clock = timesync.Timedatectl{}
		suffix, err := macSuffix(*iface)
		if err != nil {
			return err
		}
		apSSID = "Kiosk-Setup-" + suffix
		if err := writeCaptiveConf(*dnsmasqDir); err != nil {
			return fmt.Errorf("captive DNS config: %w", err)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := wifi.StartAP(ctx, apSSID); err != nil {
		return fmt.Errorf("start setup AP: %w", err)
	}
	log.Info("setup AP up", "ssid", apSSID)

	scanner := &web.Scanner{WiFi: wifi, Log: log}
	go scanner.Initial(ctx, 3, 2*time.Second)

	f := flow.New(flow.Deps{
		WiFi: wifi, Clock: clock, Server: register.NewClient(), Store: store, Log: log,
		DeviceUUID: deviceUUID, HardwareModel: model, SoftwareVersion: strings.TrimPrefix(version, "v"),
		APSSID: apSSID, Security: scanner.Security,
	})
	srv := &http.Server{
		Addr:              *listen,
		Handler:           &web.Server{Flow: f, Scanner: scanner, DeviceUUID: deviceUUID, APSSID: apSSID, Log: log},
		ReadHeaderTimeout: 10 * time.Second,
	}
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	go srv.Serve(ln)
	log.Info("portal listening", "addr", *listen)

	select {
	case <-f.Done():
		shutdown(srv)
		if !*fakeNet {
			removeCaptiveConf(*dnsmasqDir)
		}
		log.Info("handing off to normal mode")
		return nil
	case <-ctx.Done():
		log.Info("signal received, stopping")
		shutdown(srv)
		if f.Status().Phase != flow.Working {
			bg := context.Background()
			wifi.StopAP(bg)
			wifi.DeleteAP(bg)
		}
		if !*fakeNet {
			removeCaptiveConf(*dnsmasqDir)
		}
		return nil
	}
}

func shutdown(srv *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	srv.Shutdown(ctx)
}

// macSuffix returns the last 4 hex digits of the interface MAC, uppercase.
func macSuffix(iface string) (string, error) {
	b, err := os.ReadFile(filepath.Join("/sys/class/net", iface, "address"))
	if err != nil {
		return "", fmt.Errorf("read %s MAC: %w", iface, err)
	}
	mac := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(string(b)), ":", ""))
	if len(mac) < 4 {
		return "", errors.New("short MAC address")
	}
	return mac[len(mac)-4:], nil
}

func detectModel() string {
	b, _ := os.ReadFile("/proc/device-tree/model")
	if strings.Contains(string(b), "Zero 2 W") {
		return "raspberry-pi-zero-2-w"
	}
	return "raspberry-pi-zero-w"
}

// writeCaptiveConf makes NM's shared-mode dnsmasq resolve every name to the
// AP. It applies to every shared network, hence the fixed AP address.
func writeCaptiveConf(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	body := "# kiosk portal: resolve every name to the setup AP (captive portal detection)\naddress=/#/" + nm.APAddress + "\n"
	return os.WriteFile(filepath.Join(dir, captiveConf), []byte(body), 0o644)
}

func removeCaptiveConf(dir string) { os.Remove(filepath.Join(dir, captiveConf)) }
