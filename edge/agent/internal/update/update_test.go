package update

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lcdcr/edge/agent/internal/settings"
)

var ny, _ = time.LoadLocation("America/New_York")

// 2026-12-06 is a Sunday.
func at(day int, hm string) time.Time {
	t, _ := time.ParseInLocation("2006-01-02 15:04", "2026-12-0"+string(rune('6'+day))+" "+hm, ny)
	return t
}

func TestDue(t *testing.T) {
	st := settings.Settings{Timezone: "America/New_York"}
	cases := []struct {
		now  time.Time
		st   settings.Settings
		last time.Time
		want bool
	}{
		{at(0, "03:00"), st, time.Time{}, true},
		{at(0, "03:09"), st, time.Time{}, true},
		{at(0, "03:10"), st, time.Time{}, false},
		{at(0, "02:59"), st, time.Time{}, false},
		{at(1, "03:00"), st, time.Time{}, false},
		{at(0, "03:05"), st, at(0, "03:00"), false},                  // already ran
		{at(0, "03:00"), st, at(0, "03:00").AddDate(0, 0, -7), true}, // a week ago
		{at(0, "03:00"), settings.Settings{Timezone: "America/New_York", UpdatesOff: true}, time.Time{}, false},
		{at(3, "22:30"), settings.Settings{Timezone: "America/New_York", UpdateDay: 3, UpdateTime: "22:30"}, time.Time{}, true},
		{at(0, "03:00").In(time.UTC), st, time.Time{}, true},                                   // timezone from settings
		{time.Date(1970, 1, 4, 3, 0, 0, 0, time.UTC), settings.Settings{}, time.Time{}, false}, // clock not synced
	}
	for i, c := range cases {
		if got := Due(c.now, c.st, c.last); got != c.want {
			t.Errorf("case %d (%v): got %v", i, c.now, got)
		}
	}
}

type store struct{ st settings.Settings }

func (s store) Get() (settings.Settings, <-chan struct{}, error) { return s.st, nil, nil }

func TestSchedulerStartsOnce(t *testing.T) {
	dir := t.TempDir()
	now := at(0, "03:00")
	starts := 0
	s := &Scheduler{
		Settings: store{settings.Settings{Timezone: "America/New_York"}}, Provisioned: func() bool { return true },
		Start: func() error { starts++; return nil }, LastPath: filepath.Join(dir, LastFile),
		Now: func() time.Time { return now }, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	s.check()
	now = now.Add(time.Minute)
	s.check()
	if starts != 1 {
		t.Fatalf("starts %d", starts)
	}
	// After the update the agent restarts (fresh state) and reads last.json.
	os.MkdirAll(filepath.Join(dir, "update"), 0o755)
	os.WriteFile(s.LastPath, []byte(`{"time":"`+now.Format(time.RFC3339)+`","result":"ok","upgraded":4}`), 0o644)
	s2 := *s
	s2.started = time.Time{}
	now = now.Add(4 * time.Minute)
	s2.check()
	if starts != 1 {
		t.Fatalf("started again after the update: %d", starts)
	}
	if r, ok := Last(s.LastPath); !ok || r.Result != "ok" || r.Upgraded != 4 {
		t.Fatalf("last %+v %v", r, ok)
	}
}

func TestNotProvisioned(t *testing.T) {
	starts := 0
	s := &Scheduler{
		Settings: store{settings.Settings{Timezone: "America/New_York"}}, Provisioned: func() bool { return false },
		Start: func() error { starts++; return nil }, LastPath: "/nonexistent",
		Now: func() time.Time { return at(0, "03:00") }, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	s.check()
	if starts != 0 {
		t.Fatal("started before setup")
	}
}
