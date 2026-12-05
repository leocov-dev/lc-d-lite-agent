package display

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"lcdcr/edge/agent/internal/settings"
)

type fakeScreen struct {
	mu   sync.Mutex
	sets []bool
}

func (f *fakeScreen) Set(_ context.Context, on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sets = append(f.sets, on)
	return nil
}
func (f *fakeScreen) got() []bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]bool(nil), f.sets...)
}

func TestSchedulerTransitions(t *testing.T) {
	st := &settings.Store{Dir: t.TempDir()}
	st.Save(settings.Settings{Timezone: "UTC", Schedules: []settings.Schedule{{OnTime: "7:00", OffTime: "22:00"}}})
	var mu sync.Mutex
	now := time.Date(2026, 12, 7, 23, 0, 0, 0, time.UTC) // off
	scr := &fakeScreen{}
	s := &Scheduler{Settings: st, Screen: scr, Log: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
		Interval: 2 * time.Millisecond, Now: func() time.Time { mu.Lock(); defer mu.Unlock(); return now }}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	waitSets := func(n int) []bool {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if g := scr.got(); len(g) >= n {
				return g
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("sets %v, want %d", scr.got(), n)
		return nil
	}
	if g := waitSets(1); g[0] != false {
		t.Fatalf("start: %v", g)
	}
	mu.Lock()
	now = now.Add(9 * time.Hour) // 08:00 next day: on
	mu.Unlock()
	if g := waitSets(2); g[1] != true {
		t.Fatalf("morning: %v", g)
	}
	time.Sleep(20 * time.Millisecond)
	if g := scr.got(); len(g) != 2 {
		t.Fatalf("repeated sets: %v", g)
	}
}

func TestSchedulerStartsOnWithoutCommand(t *testing.T) {
	st := &settings.Store{Dir: t.TempDir()}
	scr := &fakeScreen{}
	s := &Scheduler{Settings: st, Screen: scr, Log: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), Interval: time.Millisecond}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	s.Run(ctx)
	if len(scr.got()) != 0 {
		t.Fatalf("sent %v with no schedule", scr.got())
	}
}

func TestCECCommands(t *testing.T) {
	var calls []string
	c := CEC{Device: "/dev/cec0", Run: func(_ context.Context, name string, args ...string) error {
		calls = append(calls, name+" "+strings.Join(args, " "))
		return nil
	}}
	c.Set(context.Background(), false)
	c.Set(context.Background(), true)
	want := []string{
		"cec-ctl -d /dev/cec0 --playback", "cec-ctl -d /dev/cec0 --to 0 --standby",
		"cec-ctl -d /dev/cec0 --playback", "cec-ctl -d /dev/cec0 --to 0 --image-view-on",
	}
	if strings.Join(calls, "|") != strings.Join(want, "|") {
		t.Fatalf("calls %q", calls)
	}
}
