package display

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"lcdcr/edge/agent/internal/backoff"
	"lcdcr/edge/agent/internal/linker"
	"lcdcr/edge/agent/internal/settings"
)

type fakeProc struct {
	exit    chan error
	stopped chan struct{}
	once    sync.Once
}

func (p *fakeProc) Wait() error { return <-p.exit }
func (p *fakeProc) Stop(time.Duration) {
	p.once.Do(func() { close(p.stopped); p.exit <- errors.New("killed") })
}

type harness struct {
	mu     sync.Mutex
	specs  []Spec
	procs  []*fakeProc
	starts chan int
	mem    int
	swapT  int
	swapF  int
	online bool
	modes  []string
	set    *settings.Store
	link   *fakeLink
	log    syncBuf
}

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type fakeLink struct {
	mu sync.Mutex
	s  linker.State
	ch chan struct{}
}

func (f *fakeLink) State() (linker.State, <-chan struct{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.s, f.ch
}
func (f *fakeLink) set(s linker.State) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.s = s
	close(f.ch)
	f.ch = make(chan struct{})
}

func newHarness(t *testing.T) (*harness, *Supervisor) {
	h := &harness{starts: make(chan int, 10), mem: 300, online: true, modes: []string{"1920x1080"},
		set:  &settings.Store{Dir: t.TempDir()},
		link: &fakeLink{s: linker.State{Phase: linker.PhaseLinked, DisplayURL: "https://dakboard.com/display/uuid/x"}, ch: make(chan struct{})}}
	s := &Supervisor{
		Settings: h.set, Link: h.link,
		Cog:       Cog{Bin: "cog", RuntimeDir: "/run/d-lite/browser"},
		LocalURL:  "http://127.0.0.1:8090/",
		Online:    func(context.Context) bool { h.mu.Lock(); defer h.mu.Unlock(); return h.online },
		LocalPoll: 5 * time.Millisecond,
		Start: func(sp Spec) (Proc, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			p := &fakeProc{exit: make(chan error, 1), stopped: make(chan struct{})}
			h.specs = append(h.specs, sp)
			h.procs = append(h.procs, p)
			h.starts <- len(h.procs)
			return p, nil
		},
		Modes:          func() []string { h.mu.Lock(); defer h.mu.Unlock(); return h.modes },
		MemAvailableMB: func() (int, bool) { h.mu.Lock(); defer h.mu.Unlock(); return h.mem, true },
		SwapMB:         func() (int, int, bool) { h.mu.Lock(); defer h.mu.Unlock(); return h.swapT, h.swapF, true },
		Log:            slog.New(slog.NewTextHandler(&h.log, nil)),
		LowMemMB:       80, LowSwapPct: 25, MemMinUptime: 0, PollInterval: 5 * time.Millisecond,
		StopGrace: time.Second, CrashBackoff: backoff.Backoff{Base: time.Millisecond, Max: 2 * time.Millisecond},
		StableRuntime: time.Minute,
	}
	return h, s
}

func run(t *testing.T, s *Supervisor) func() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	return func() { cancel(); <-done }
}

func waitStart(t *testing.T, h *harness, n int) {
	t.Helper()
	for {
		select {
		case got := <-h.starts:
			if got >= n {
				return
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("browser start %d never happened; log:\n%s", n, h.log.String())
		}
	}
}

func (h *harness) proc(i int) *fakeProc { h.mu.Lock(); defer h.mu.Unlock(); return h.procs[i] }
func (h *harness) spec(i int) Spec      { h.mu.Lock(); defer h.mu.Unlock(); return h.specs[i] }

func TestSpecFlags(t *testing.T) {
	sp := Cog{Bin: "cog", RuntimeDir: "/run/d-lite/browser"}.
		Spec("http://127.0.0.1:8090/", settings.Settings{Orientation: 90, Timezone: "Europe/Berlin"}, []string{"3840x2160", "1920x1080"})
	args := strings.Join(sp.Args, " ")
	env := strings.Join(sp.Env, " ")
	for _, want := range []string{"--platform=drm", "renderer=gles,rotation=3", "--webprocess-failure=restart", "http://127.0.0.1:8090/"} {
		if !strings.Contains(args, want) {
			t.Errorf("args %q missing %q", args, want)
		}
	}
	for _, want := range []string{"WEBKIT_SKIA_MSAA_SAMPLE_COUNT=0", "TZ=Europe/Berlin", "COG_PLATFORM_DRM_VIDEO_MODE=1920x1080", "XDG_CACHE_HOME=/run/d-lite/browser/cache"} {
		if !strings.Contains(env, want) {
			t.Errorf("env %q missing %q", env, want)
		}
	}
	if strings.Contains(env, "WEBKIT_SKIA_ENABLE_CPU_RENDERING") {
		t.Error("GPU painting setting must never be passed")
	}
}

func TestRestartsAfterCrash(t *testing.T) {
	h, s := newHarness(t)
	defer run(t, s)()
	waitStart(t, h, 1)
	h.proc(0).exit <- errors.New("segfault")
	waitStart(t, h, 2)
}

func TestRestartsOnDisplaySettingsOnly(t *testing.T) {
	h, s := newHarness(t)
	defer run(t, s)()
	waitStart(t, h, 1)
	// Schedule-only change: no restart.
	if err := h.set.Save(settings.Settings{Schedules: []settings.Schedule{{OnTime: "7:00", OffTime: "22:00"}}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	select {
	case <-h.proc(0).stopped:
		t.Fatal("restarted for a schedule change")
	default:
	}
	if err := h.set.Save(settings.Settings{Orientation: 270}); err != nil {
		t.Fatal(err)
	}
	waitStart(t, h, 2)
	if !strings.Contains(strings.Join(h.spec(1).Args, " "), "rotation=1") {
		t.Fatalf("new spec %v", h.spec(1).Args)
	}
}

func TestRestartsWhenUnlinked(t *testing.T) {
	h, s := newHarness(t)
	defer run(t, s)()
	waitStart(t, h, 1)
	h.link.set(linker.State{Phase: linker.PhaseLinked, DisplayURL: "https://dakboard.com/display/uuid/x", LastCheckIn: time.Now()})
	time.Sleep(30 * time.Millisecond)
	select {
	case <-h.proc(0).stopped:
		t.Fatal("restarted for a check-in")
	default:
	}
	h.link.set(linker.State{Phase: linker.PhaseLinking})
	waitStart(t, h, 2)
}

func TestRestartsOnLowMemory(t *testing.T) {
	h, s := newHarness(t)
	defer run(t, s)()
	waitStart(t, h, 1)
	h.mu.Lock()
	h.mem = 50
	h.mu.Unlock()
	waitStart(t, h, 2)
	if !strings.Contains(h.log.String(), "low memory") {
		t.Fatal("no low memory log")
	}
}

func TestRestartsOnLowSwap(t *testing.T) {
	h, s := newHarness(t)
	h.swapT, h.swapF = 192, 100
	defer run(t, s)()
	waitStart(t, h, 1)
	h.mu.Lock()
	h.swapF = 40 // 21% free
	h.mu.Unlock()
	waitStart(t, h, 2)
	if !strings.Contains(h.log.String(), "low swap") {
		t.Fatal("no low swap log")
	}
}

func TestSwapLow(t *testing.T) {
	for _, c := range []struct {
		total, free int
		ok, want    bool
	}{
		{0, 0, true, false},     // no swap
		{192, 48, true, false},  // exactly 25%
		{192, 47, true, true},   // below
		{192, 10, false, false}, // unknown
	} {
		s := &Supervisor{LowSwapPct: 25, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
			SwapMB: func() (int, int, bool) { return c.total, c.free, c.ok }}
		if got := s.swapLow(); got != c.want {
			t.Errorf("swapLow(%d, %d, %v) = %v, want %v", c.total, c.free, c.ok, got, c.want)
		}
	}
	if (&Supervisor{LowSwapPct: 25}).swapLow() {
		t.Error("nil SwapMB reported low")
	}
}

func TestRestartsOnModeChange(t *testing.T) {
	h, s := newHarness(t)
	defer run(t, s)()
	waitStart(t, h, 1)
	h.mu.Lock()
	h.modes = []string{"3840x2160", "1920x1080"}
	h.mu.Unlock()
	waitStart(t, h, 2)
	if !strings.Contains(strings.Join(h.spec(1).Env, " "), "COG_PLATFORM_DRM_VIDEO_MODE=1920x1080") {
		t.Fatalf("env %v", h.spec(1).Env)
	}
}

func TestNextMidnight(t *testing.T) {
	ny, _ := time.LoadLocation("America/New_York")
	t0 := time.Date(2026, 12, 5, 23, 59, 0, 0, ny)
	if got := NextMidnight(t0, ny); !got.Equal(time.Date(2026, 12, 6, 0, 0, 0, 0, ny)) {
		t.Fatalf("got %v", got)
	}
	// DST start in New York: 2027-03-14.
	t1 := time.Date(2027, 3, 13, 12, 0, 0, 0, ny)
	if got := NextMidnight(t1, ny); got.Sub(t1) != 12*time.Hour {
		t.Fatalf("got %v", got.Sub(t1))
	}
}

func lastArg(sp Spec) string { return sp.Args[len(sp.Args)-1] }

func TestStartsOnDisplayURLWhenLinkedAndOnline(t *testing.T) {
	h, s := newHarness(t)
	defer run(t, s)()
	waitStart(t, h, 1)
	if got := lastArg(h.spec(0)); got != "https://dakboard.com/display/uuid/x" {
		t.Fatalf("url %q", got)
	}
}

func TestLocalPageUntilOnlineThenDisplayURL(t *testing.T) {
	h, s := newHarness(t)
	h.online = false
	defer run(t, s)()
	waitStart(t, h, 1)
	if got := lastArg(h.spec(0)); got != "http://127.0.0.1:8090/" {
		t.Fatalf("offline url %q", got)
	}
	h.mu.Lock()
	h.online = true
	h.mu.Unlock()
	waitStart(t, h, 2)
	if got := lastArg(h.spec(1)); got != "https://dakboard.com/display/uuid/x" {
		t.Fatalf("online url %q", got)
	}
}

func TestLocalPageWhileLinkingThenDisplayURL(t *testing.T) {
	h, s := newHarness(t)
	h.link.s = linker.State{Phase: linker.PhaseLinking, Code: "ABC123"}
	defer run(t, s)()
	waitStart(t, h, 1)
	if got := lastArg(h.spec(0)); got != "http://127.0.0.1:8090/" {
		t.Fatalf("linking url %q", got)
	}
	h.link.set(linker.State{Phase: linker.PhaseLinked, DisplayURL: "https://dakboard.com/display/uuid/new"})
	waitStart(t, h, 2)
	if got := lastArg(h.spec(1)); got != "https://dakboard.com/display/uuid/new" {
		t.Fatalf("linked url %q", got)
	}
}

func TestScreenOffStopsBrowserAndBlanks(t *testing.T) {
	h, s := newHarness(t)
	var mu sync.Mutex
	var blanks []bool
	s.Blank = func(off bool) error { mu.Lock(); blanks = append(blanks, off); mu.Unlock(); return nil }
	defer run(t, s)()
	waitStart(t, h, 1)
	scr := Screens{s}
	scr.Set(context.Background(), false)
	h.mu.Lock()
	p := h.procs[0]
	h.mu.Unlock()
	select {
	case <-p.stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("browser not stopped on screen off")
	}
	time.Sleep(20 * time.Millisecond)
	h.mu.Lock()
	if len(h.procs) != 1 {
		t.Fatal("browser restarted while screen off")
	}
	h.mu.Unlock()
	scr.Set(context.Background(), true)
	waitStart(t, h, 2)
	mu.Lock()
	defer mu.Unlock()
	if len(blanks) != 2 || !blanks[0] || blanks[1] {
		t.Fatalf("blank calls %v", blanks)
	}
}

type recScreen struct {
	name string
	log  *[]string
	err  error
}

func (r recScreen) Set(_ context.Context, on bool) error {
	*r.log = append(*r.log, fmt.Sprint(r.name, on))
	return r.err
}

func TestScreensOrderAndErrors(t *testing.T) {
	var got []string
	ss := Screens{recScreen{"cec", &got, errors.New("no ack")}, recScreen{"sup", &got, nil}}
	if err := ss.Set(context.Background(), false); err == nil {
		t.Fatal("CEC error lost")
	}
	ss.Set(context.Background(), true)
	if want := []string{"cecfalse", "supfalse", "suptrue", "cectrue"}; !slices.Equal(got, want) {
		t.Fatalf("%v", got)
	}
}
