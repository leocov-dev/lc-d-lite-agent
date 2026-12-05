// Package update starts the weekly system update at the time set in the
// settings and reads the last result for the management portal.
//
// The work is done by the image's d-lite-update script (see
// edge/image/AGENTS.md): it turns the read-only overlay off, reboots, runs
// apt, turns the overlay back on, writes Result to <data>/update/last.json
// and reboots. The agent does not run on that update boot.
package update

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"time"

	"lcdcr/edge/agent/internal/settings"
)

// LastFile is the result file under the data dir.
const LastFile = "update/last.json"

// Window is how long after the set time the update may still start (the
// check runs every Interval; a reboot or clock step may skip a tick).
const Window = 10 * time.Minute

// notBefore is a clock sanity check: before this, the clock has not synced
// (no RTC), and the weekday is meaningless.
var notBefore = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// Result is what the update script records.
type Result struct {
	Time     time.Time `json:"time"`
	Result   string    `json:"result"` // "ok", "failed", "no network"
	Upgraded int       `json:"upgraded"`
}

// Last reads the last result; ok false if there is none.
func Last(path string) (Result, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Result{}, false
	}
	var r Result
	if json.Unmarshal(b, &r) != nil || r.Time.IsZero() {
		return Result{}, false
	}
	return r, true
}

// SettingsSource is settings.Store.
type SettingsSource interface {
	Get() (settings.Settings, <-chan struct{}, error)
}

// Scheduler starts the update when it is due.
type Scheduler struct {
	Settings    SettingsSource
	Provisioned func() bool
	// Start starts the update (systemctl start --no-block d-lite-update.service).
	Start    func() error
	LastPath string
	Interval time.Duration // 30 s
	Now      func() time.Time
	Log      *slog.Logger

	started time.Time
}

// Due reports whether the weekly update should start at now (in the
// settings' timezone). last is the previous start or result, zero if none.
func Due(now time.Time, st settings.Settings, last time.Time) bool {
	if st.UpdatesOff || now.Before(notBefore) {
		return false
	}
	if !last.IsZero() && now.Sub(last) < 20*time.Hour {
		return false
	}
	loc := time.Local
	if st.Timezone != "" {
		if l, err := time.LoadLocation(st.Timezone); err == nil {
			loc = l
		}
	}
	now = now.In(loc)
	day, hm := st.UpdateAt()
	t, err := time.ParseInLocation("15:04", hm, loc)
	if err != nil {
		return false
	}
	at := time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, loc)
	return now.Weekday() == day && !now.Before(at) && now.Before(at.Add(Window))
}

func (s *Scheduler) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Run checks every Interval until ctx ends.
func (s *Scheduler) Run(ctx context.Context) {
	t := time.NewTicker(s.Interval)
	defer t.Stop()
	for {
		s.check()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Scheduler) check() {
	if s.Provisioned != nil && !s.Provisioned() {
		return
	}
	st, _, _ := s.Settings.Get()
	last := s.started
	if r, ok := Last(s.LastPath); ok && r.Time.After(last) {
		last = r.Time
	}
	now := s.now()
	if !Due(now, st, last) {
		return
	}
	s.started = now
	s.Log.Info("starting weekly system update (the device reboots twice)")
	if err := s.Start(); err != nil {
		s.Log.Error("start system update", "error", err)
	}
}
