// Command d-lite-agent links the device to a DAKboard account, checks in,
// runs the browser that shows the DAKboard screen, applies the screen
// schedule, and serves the local pages: the link-code page the display shows
// (localhost) and the management portal (LAN, port 80). See ../../AGENTS.md.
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
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"syscall"
	"time"

	"lcdcr/edge/agent/internal/backoff"
	"lcdcr/edge/agent/internal/console"
	"lcdcr/edge/agent/internal/dakboard"
	"lcdcr/edge/agent/internal/display"
	"lcdcr/edge/agent/internal/identity"
	"lcdcr/edge/agent/internal/linker"
	"lcdcr/edge/agent/internal/manage"
	"lcdcr/edge/agent/internal/settings"
	"lcdcr/edge/agent/internal/status"
	"lcdcr/edge/agent/internal/sysinfo"
	"lcdcr/edge/agent/internal/update"
)

// version is set at build time (-ldflags "-X main.version=..."). DAKboard
// shows it as a two-decimal number, so releases are MAJOR.MM.
var version = "0.00"

var releaseRe = regexp.MustCompile(`^\d+\.\d{2}$`)

func main() {
	if err := run(); err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("d-lite-agent exiting", "error", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		dataDir     = flag.String("data-dir", "/data", "writable config partition")
		baseURL     = flag.String("base-url", dakboard.DefaultBaseURL, "DAKboard base URL")
		listen      = flag.String("status-listen", "127.0.0.1:8090", "local status page address (keep on localhost)")
		manageAddr  = flag.String("manage-listen", ":80", "management portal address (LAN only; empty disables)")
		iface       = flag.String("iface", "wlan0", "Wi-Fi interface for signal strength")
		checkIn     = flag.Duration("checkin-interval", time.Hour, "time between check-ins")
		browser     = flag.Bool("browser", true, "run the browser (Cog) on the display")
		cogBin      = flag.String("cog", "cog", "Cog binary")
		browserUser = flag.String("browser-user", "d-lite-display", "user the browser runs as (empty: same as agent)")
		runtimeDir  = flag.String("browser-dir", "/run/d-lite/browser", "browser profile, cache and runtime dir (tmpfs)")
		sysDRM      = flag.String("sys-drm", "/sys/class/drm", "DRM sysfs directory")
		cecDev      = flag.String("cec", "/dev/cec0", "HDMI-CEC device for the screen schedule")
		fbBlank     = flag.String("fb-blank", "/sys/class/graphics/fb0/blank", "fbdev blank control, for the screen schedule")
		issuePath   = flag.String("console-issue", "/run/d-lite/issue", "login prompt message file (/etc/issue.d/d-lite.issue links here; empty disables)")
		fbconRotate = flag.String("fbcon-rotate", "/sys/class/graphics/fbcon/rotate_all", "console rotation control (empty leaves it alone)")
		showVer     = flag.Bool("version", false, "print version and exit")
	)
	flag.Parse()
	if *showVer {
		fmt.Println(version)
		return nil
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	slog.SetDefault(log)

	release := version
	if !releaseRe.MatchString(release) {
		release = "0.00"
	}
	if host, _, err := net.SplitHostPort(*listen); err != nil || !net.ParseIP(host).IsLoopback() {
		return fmt.Errorf("-status-listen %q: must be a loopback address", *listen)
	}

	set := &settings.Store{Dir: *dataDir}
	if st, _, err := set.Get(); err != nil {
		log.Warn("settings unreadable; using defaults", "error", err)
	} else if st.Timezone != "" {
		if err := setTimezone(st.Timezone); err != nil {
			log.Warn("apply timezone", "error", err)
		}
	}
	modes := func() []string { return display.Modes(*sysDRM) }

	l := &linker.Linker{
		API:   dakboard.New(*baseURL, "d-lite-agent/"+version),
		Store: &identity.Store{Dir: *dataDir},
		Report: func() dakboard.Report {
			st, _, _ := set.Get()
			return dakboard.Report{
				IPAddrs:      sysinfo.IPAddrs(),
				Release:      release,
				DeviceModel:  sysinfo.Model(),
				MonitorModel: sysinfo.MonitorName(),
				WiFiStrength: sysinfo.WiFiStrength(*iface),
				Config:       checkInConfig(st),
			}
		},
		Log:             log,
		PollInterval:    5 * time.Second,
		CodeLifetime:    15 * time.Minute,
		CheckInInterval: *checkIn,
		RetryBase:       10 * time.Second,
		RetryMax:        5 * time.Minute,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Until Wi-Fi setup completes, the display shows setup instructions and the
	// setup portal owns port 80; linking and the management portal wait.
	marker := filepath.Join(*dataDir, "provisioning", "complete")
	provisioned := func() bool { _, err := os.Stat(marker); return err == nil }
	setup := func() (bool, string) {
		if provisioned() {
			return false, ""
		}
		return true, "d-lite-setup-" + sysinfo.MACSuffix(*iface)
	}

	probe := status.ProbeDAKboard(&http.Client{Timeout: 8 * time.Second}, *baseURL)
	if err := serve(ctx, *listen, status.Handler(l, probe, setup)); err != nil {
		return err
	}

	if *browser {
		launcher, err := browserLauncher(*runtimeDir, *browserUser)
		if err != nil {
			return err
		}
		sup := &display.Supervisor{
			Settings: set, Link: l,
			Cog:      display.Cog{Bin: *cogBin, RuntimeDir: *runtimeDir},
			LocalURL: "http://" + *listen + "/", Online: probe, LocalPoll: 5 * time.Second,
			Start: launcher.Start, Modes: modes,
			MemAvailableMB: func() (int, bool) { _, av, ok := sysinfo.Meminfo(); return av, ok },
			Log:            log,
			LowMemMB:       80, MemMinUptime: 10 * time.Minute, PollInterval: 30 * time.Second,
			StopGrace: 5 * time.Second, CrashBackoff: backoff.Backoff{Base: 2 * time.Second, Max: time.Minute},
			StableRuntime: 2 * time.Minute, Blank: display.FBBlank(*fbBlank),
		}
		go sup.Run(ctx)
		sched := &display.Scheduler{Settings: set, Screen: display.Screens{display.CEC{Device: *cecDev}, sup}, Log: log, Interval: 30 * time.Second}
		go sched.Run(ctx)
	}
	if *issuePath != "" {
		con := &console.Console{
			Link: l, Settings: set, Setup: setup, IssuePath: *issuePath, RotatePath: *fbconRotate,
			Reload: func() error { return exec.Command("/sbin/agetty", "--reload").Run() },
			Poll:   2 * time.Second, Log: log,
		}
		go con.Run(ctx)
	}
	upd := &update.Scheduler{
		Settings: set, Provisioned: provisioned, LastPath: filepath.Join(*dataDir, update.LastFile),
		Start:    func() error { return exec.Command("systemctl", "start", "--no-block", "d-lite-update.service").Run() },
		Interval: 30 * time.Second, Log: log,
	}
	go upd.Run(ctx)
	log.Info("d-lite-agent started", "version", version, "release", release, "status", "http://"+*listen+"/", "manage", *manageAddr)

	if !provisioned() {
		log.Info("waiting for Wi-Fi setup to complete")
		for !provisioned() {
			if !sleepCtx(ctx, 2*time.Second) {
				return ctx.Err()
			}
		}
		log.Info("Wi-Fi setup complete")
		// The setup portal may have written the timezone.
		if err := set.Reload(); err != nil {
			log.Warn("settings unreadable after setup", "error", err)
		} else if st, _, _ := set.Get(); st.Timezone != "" {
			if err := setTimezone(st.Timezone); err != nil {
				log.Warn("apply timezone", "error", err)
			}
		}
	}
	if *manageAddr != "" {
		portal := &manage.Portal{
			DataDir: *dataDir, Settings: set, Link: l, Modes: modes, Meminfo: sysinfo.Meminfo,
			IPs: sysinfo.IPAddrs, Version: version, ZoneinfoDir: "/usr/share/zoneinfo",
			Reboot:        func() error { return exec.Command("systemctl", "reboot").Run() },
			ApplyPassword: func() error { return exec.Command("systemctl", "restart", "d-lite-admin-password.service").Run() },
			ApplyTimezone: setTimezone,
			SetSSH: func(on bool) error {
				verb := "stop"
				if on {
					verb = "start"
				}
				return exec.Command("systemctl", verb, "ssh.service").Run()
			},
			LastUpdate: func() (update.Result, bool) { return update.Last(filepath.Join(*dataDir, update.LastFile)) },
			Log:        log,
		}
		// The setup portal may still be releasing port 80: keep trying.
		// The portal is optional: never stop the display for it.
		go func() {
			for {
				err := serve(ctx, *manageAddr, portal.Handler())
				if err == nil {
					log.Info("management portal listening", "addr", *manageAddr)
					return
				}
				log.Warn("management portal: listen failed; retrying", "error", err)
				if !sleepCtx(ctx, 5*time.Second) {
					return
				}
			}
		}()
	}

	return l.Run(ctx)
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func serve(ctx context.Context, addr string, h http.Handler) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: time.Minute}
	go srv.Serve(ln)
	go func() { <-ctx.Done(); srv.Close() }()
	return nil
}

// checkInConfig reports settings in the keys DAK OS uses in its config.
func checkInConfig(st settings.Settings) map[string]any {
	tz := st.Timezone
	if tz == "" {
		tz = sysinfo.Timezone()
	}
	res := st.VideoMode
	if res == "" {
		res = "auto"
	}
	scheds := []map[string]any{}
	for _, s := range st.Schedules {
		m := map[string]any{"on_time": s.OnTime, "off_time": s.OffTime}
		if len(s.Days) > 0 {
			m["days"] = s.Days
		}
		scheds = append(scheds, m)
	}
	return map[string]any{
		"timezone":           tz,
		"screen_orientation": strconv.Itoa(st.Orientation),
		"resolution":         res,
		"schedules":          scheds,
	}
}

// setTimezone sets the system timezone through systemd-timedated.
func setTimezone(tz string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "timedatectl", "set-timezone", tz).CombinedOutput()
	if err != nil {
		return fmt.Errorf("timedatectl: %v: %s", err, out)
	}
	return nil
}

// browserLauncher runs Cog as name (with its groups) when the agent is root.
func browserLauncher(dir, name string) (display.ExecLauncher, error) {
	l := display.ExecLauncher{RuntimeDir: dir, UID: -1, GID: -1}
	if name == "" || os.Geteuid() != 0 {
		return l, nil
	}
	u, err := user.Lookup(name)
	if err != nil {
		return l, fmt.Errorf("browser user: %w", err)
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	l.UID, l.GID = uid, gid
	gids, _ := u.GroupIds()
	for _, g := range gids {
		if n, err := strconv.Atoi(g); err == nil {
			l.Groups = append(l.Groups, uint32(n))
		}
	}
	return l, nil
}
