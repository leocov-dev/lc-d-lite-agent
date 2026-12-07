// Package display runs the browser that shows the DAKboard screen and the
// screen on/off schedule. See "Design" and "Browser spike" in .plan/d-lite.md.
package display

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"lcdcr/edge/agent/internal/backoff"
	"lcdcr/edge/agent/internal/linker"
	"lcdcr/edge/agent/internal/settings"
)

// SettingsSource is settings.Store.
type SettingsSource interface {
	Get() (settings.Settings, <-chan struct{}, error)
}

// LinkSource is linker.Linker.
type LinkSource interface {
	State() (linker.State, <-chan struct{})
}

// Supervisor keeps one browser running and restarts it:
//   - when it exits (crash), with backoff if it keeps dying quickly;
//   - every day at local midnight;
//   - when MemAvailable falls below LowMemMB (WebKit keeps ~15 MB per reload),
//     or when compressed swap (zram) is nearly full: MemAvailable does not
//     count swap, so with zram it falls late, after the system has started
//     compressing pages it still uses;
//   - when display settings (orientation, mode, timezone) change;
//   - when the device stops being linked or its display URL changes, so the
//     local page can show a new link code;
//   - when the display's mode list changes (a display switched on after boot);
//   - when it shows the local page and the DAKboard screen becomes
//     available (linked and reachable).
//
// While the screen schedule has the screen off (Set(ctx, false)) the
// browser is stopped and the display blanked (DPMS off through fbdev), which
// works on any HDMI display, CEC or not, and saves CPU and power.
//
// It launches the DAKboard display URL directly when the device is linked
// and DAKboard is reachable, else the agent's local page (setup, link code,
// no connection). Never navigating from the local page to DAKboard inside
// one browser run matters: WebKit keeps the old web process (~45 MB) after a
// cross-site navigation.
type Supervisor struct {
	Settings SettingsSource
	Link     LinkSource
	Cog      Cog
	LocalURL string
	// Online reports whether DAKboard is reachable.
	Online func(ctx context.Context) bool
	// LocalPoll is how often to check for the DAKboard screen while the
	// local page is shown (5 s).
	LocalPoll time.Duration
	Start     func(Spec) (Proc, error)
	Modes     func() []string
	// MemAvailableMB returns MemAvailable; ok false if unknown.
	MemAvailableMB func() (int, bool)
	// SwapMB returns SwapTotal and SwapFree; nil or ok false skips the
	// swap check, as does a total of 0 (no swap).
	SwapMB func() (total, free int, ok bool)
	Log    *slog.Logger

	LowMemMB      int           // 80
	LowSwapPct    int           // restart when SwapFree is below this % of SwapTotal (25); 0 disables
	MemMinUptime  time.Duration // no memory restart sooner than this after a start (10 min)
	PollInterval  time.Duration // memory and mode checks (30 s)
	StopGrace     time.Duration // TERM to KILL (5 s)
	CrashBackoff  backoff.Backoff
	StableRuntime time.Duration // a run this long resets the crash backoff (2 min)
	Now           func() time.Time
	// Blank turns the display signal off (true) or on; nil does nothing.
	// Called only while the browser is stopped.
	Blank func(off bool) error

	mu      sync.Mutex
	paused  bool
	pauseCh chan struct{} // closed when paused changes
}

// Set implements Screen: off stops the browser and blanks the display.
func (s *Supervisor) Set(_ context.Context, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.paused == !on {
		return nil
	}
	s.paused = !on
	if s.pauseCh != nil {
		close(s.pauseCh)
	}
	s.pauseCh = make(chan struct{})
	return nil
}

func (s *Supervisor) pauseState() (bool, <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pauseCh == nil {
		s.pauseCh = make(chan struct{})
	}
	return s.paused, s.pauseCh
}

// waitUnpaused blanks the display and blocks while paused. It reports
// false if ctx ended.
func (s *Supervisor) waitUnpaused(ctx context.Context) bool {
	paused, ch := s.pauseState()
	if !paused {
		return true
	}
	s.blank(true)
	for paused {
		select {
		case <-ctx.Done():
			s.blank(false)
			return false
		case <-ch:
		}
		paused, ch = s.pauseState()
	}
	s.blank(false)
	return true
}

func (s *Supervisor) blank(off bool) {
	if s.Blank == nil {
		return
	}
	if err := s.Blank(off); err != nil {
		s.Log.Warn("display blanking failed", "off", off, "error", err)
	}
}

func (s *Supervisor) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// display-relevant settings: a change to these restarts the browser.
func displayKey(st settings.Settings) [3]any {
	return [3]any{st.Orientation, st.VideoMode, st.Timezone}
}

// NextMidnight is the next local midnight after t in loc.
func NextMidnight(t time.Time, loc *time.Location) time.Time {
	l := t.In(loc)
	return time.Date(l.Year(), l.Month(), l.Day()+1, 0, 0, 0, 0, loc)
}

func location(tz string) *time.Location {
	if tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			return loc
		}
	}
	return time.Local
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Run blocks until ctx ends, then stops the browser.
func (s *Supervisor) Run(ctx context.Context) error {
	for ctx.Err() == nil {
		if !s.waitUnpaused(ctx) {
			break
		}
		st, _, err := s.Settings.Get()
		if err != nil {
			s.Log.Warn("settings unreadable; using defaults", "error", err)
		}
		modes := s.Modes()
		link := s.settledLink(ctx)
		url, remote := s.LocalURL, false
		if s.screenReady(ctx, link) {
			url, remote = link.DisplayURL, true
		}
		spec := s.Cog.Spec(url, st, modes)
		proc, err := s.Start(spec)
		if err != nil {
			d := s.CrashBackoff.Next()
			s.Log.Error("browser start failed", "error", err, "retry_in", d)
			if !sleepCtx(ctx, d) {
				break
			}
			continue
		}
		started := s.now()
		page := "local"
		if remote {
			page = "dakboard"
		}
		s.Log.Info("browser started", "page", page, "orientation", st.Orientation, "mode", orAuto(ChooseMode(st.VideoMode, modes)))
		exited := make(chan error, 1)
		go func() { exited <- proc.Wait() }()

		reason := s.watch(ctx, st, modes, remote, started, exited)
		if reason == "exited" {
			runtime := s.now().Sub(started)
			if runtime >= s.StableRuntime {
				s.CrashBackoff.Reset()
			}
			d := s.CrashBackoff.Next()
			s.Log.Warn("browser exited; restarting", "after", runtime.Round(time.Second), "retry_in", d)
			if !sleepCtx(ctx, d) {
				break
			}
			continue
		}
		proc.Stop(s.StopGrace)
		<-exited
		if ctx.Err() != nil {
			break
		}
		s.CrashBackoff.Reset()
		if reason == "screen off" {
			s.Log.Info("browser stopped", "reason", reason)
			continue
		}
		s.Log.Info("browser restarted", "reason", reason)
	}
	return ctx.Err()
}

// settledLink waits up to 5 s for the linker to leave "starting" (loading
// the saved identity at boot), so a linked device opens DAKboard directly
// instead of flashing the local page first.
func (s *Supervisor) settledLink(ctx context.Context) linker.State {
	l, ch := s.Link.State()
	t := time.NewTimer(5 * time.Second)
	defer t.Stop()
	for l.Phase == linker.PhaseStarting {
		select {
		case <-ch:
			l, ch = s.Link.State()
		case <-t.C:
			return l
		case <-ctx.Done():
			return l
		}
	}
	return l
}

// screenReady reports whether the DAKboard screen can be shown now.
func (s *Supervisor) screenReady(ctx context.Context, l linker.State) bool {
	if l.Phase != linker.PhaseLinked || l.DisplayURL == "" {
		return false
	}
	octx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return s.Online(octx)
}

// watch waits for a reason to restart. "exited" means the browser ended.
func (s *Supervisor) watch(ctx context.Context, st settings.Settings, modes []string, remote bool, started time.Time, exited <-chan error) string {
	link, linkCh := s.Link.State()
	_, setCh, _ := s.Settings.Get()
	midnight := time.NewTimer(NextMidnight(s.now(), location(st.Timezone)).Sub(s.now()))
	defer midnight.Stop()
	poll := time.NewTicker(s.PollInterval)
	defer poll.Stop()
	paused, pauseCh := s.pauseState()
	if paused {
		return "screen off"
	}
	// While the local page is up, look for the DAKboard screen.
	var local <-chan time.Time
	if !remote {
		t := time.NewTicker(s.LocalPoll)
		defer t.Stop()
		local = t.C
	}
	for {
		select {
		case <-ctx.Done():
			return "shutdown"
		case <-exited:
			return "exited"
		case <-pauseCh:
			if p, _ := s.pauseState(); p {
				return "screen off"
			}
			_, pauseCh = s.pauseState()
		case <-midnight.C:
			return "midnight"
		case <-setCh:
			var ns settings.Settings
			ns, setCh, _ = s.Settings.Get()
			if displayKey(ns) != displayKey(st) {
				return "settings changed"
			}
		case <-linkCh:
			var nl linker.State
			nl, linkCh = s.Link.State()
			if remote && (nl.Phase != linker.PhaseLinked || nl.DisplayURL != link.DisplayURL) {
				return "link changed"
			}
			if !remote && s.screenReady(ctx, nl) {
				return "DAKboard screen available"
			}
			link = nl
		case <-local:
			if s.screenReady(ctx, link) {
				return "DAKboard screen available"
			}
		case <-poll.C:
			if m := s.Modes(); len(m) > 0 && !sameStrings(m, modes) {
				return "display modes changed"
			}
			if s.now().Sub(started) >= s.MemMinUptime {
				if mb, ok := s.MemAvailableMB(); ok && mb < s.LowMemMB {
					s.Log.Warn("low memory", "mem_available_mb", mb)
					return "low memory"
				}
				if s.swapLow() {
					return "low swap"
				}
			}
		}
	}
}

// swapLow reports whether swap is in use and less than LowSwapPct is free.
func (s *Supervisor) swapLow() bool {
	if s.SwapMB == nil || s.LowSwapPct <= 0 {
		return false
	}
	total, free, ok := s.SwapMB()
	if !ok || total <= 0 || free*100 >= total*s.LowSwapPct {
		return false
	}
	s.Log.Warn("low swap", "swap_total_mb", total, "swap_free_mb", free)
	return true
}

func orAuto(m string) string {
	if m == "" {
		return "preferred"
	}
	return m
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
