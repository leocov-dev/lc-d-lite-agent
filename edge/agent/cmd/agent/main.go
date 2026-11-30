// Command agent is the kiosk device agent: MQTT session, heartbeats,
// commands and config sync. See ../../AGENTS.md.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"lcdcr/edge/agent/internal/agent"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "0.1.0-dev"

func main() {
	var (
		dataDir   = flag.String("data-dir", "/data", "writable config partition")
		rebootCmd = flag.String("reboot-command", "systemctl reboot", "run through /bin/sh for the restart and reregister commands")
		timeWait  = flag.Duration("time-wait", 90e9, "how long to wait for NTP before the first TLS connection")
		showVer   = flag.Bool("version", false, "print version and exit")
	)
	flag.Parse()
	if *showVer {
		fmt.Println(version)
		return
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	err := agent.Run(ctx, agent.Options{DataDir: *dataDir, RebootCommand: *rebootCmd, TimeWait: *timeWait, Version: version}, log)
	if err != nil {
		log.Error("agent exiting", "error", err)
		os.Exit(1)
	}
}
