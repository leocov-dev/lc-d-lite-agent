// Package timesync waits for systemd-timesyncd to report NTP sync, so TLS
// validation does not fail on a stale clock (Spike 7).
package timesync

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"
)

type Checker interface {
	Synced(ctx context.Context) (bool, error)
}

// Timedatectl asks systemd via `timedatectl show -p NTPSynchronized`.
type Timedatectl struct{}

func (Timedatectl) Synced(ctx context.Context) (bool, error) {
	out, err := exec.CommandContext(ctx, "timedatectl", "show", "-p", "NTPSynchronized", "--value").Output()
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(string(out)) == "yes", nil
}

// Always is a Checker that is always synced (dev mode, tests).
type Always struct{}

func (Always) Synced(context.Context) (bool, error) { return true, nil }

var ErrTimeout = errors.New("network time not synchronized")

// Wait polls c until synced or timeout.
func Wait(ctx context.Context, c Checker, timeout, poll time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		if ok, _ := c.Synced(ctx); ok {
			return nil
		}
		select {
		case <-ctx.Done():
			return ErrTimeout
		case <-time.After(poll):
		}
	}
}
