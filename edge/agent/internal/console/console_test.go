package console

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"lcdcr/edge/agent/internal/linker"
	"lcdcr/edge/agent/internal/settings"
)

type fakeLink struct {
	mu sync.Mutex
	st linker.State
	ch chan struct{}
}

func (f *fakeLink) State() (linker.State, <-chan struct{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ch == nil {
		f.ch = make(chan struct{})
	}
	return f.st, f.ch
}

func (f *fakeLink) set(st linker.State) {
	f.mu.Lock()
	f.st = st
	if f.ch != nil {
		close(f.ch)
	}
	f.ch = make(chan struct{})
	f.mu.Unlock()
}

func TestIssue(t *testing.T) {
	s := Issue(true, `d-lite-setup-AB\12`, linker.State{})
	if !strings.Contains(s, `join the Wi-Fi network d-lite-setup-AB\\12`) || strings.Contains(s, "Settings") {
		t.Fatalf("setup:\n%s", s)
	}
	s = Issue(false, "", linker.State{Phase: linker.PhaseLinking, Code: "K7Q2XM"})
	if !strings.Contains(s, "Link code: K7Q2XM") || !strings.Contains(s, `http://\4/`) {
		t.Fatalf("linking:\n%s", s)
	}
	s = Issue(false, "", linker.State{Phase: linker.PhaseLinked, Code: "OLD", DisplayURL: "https://x/SECRET"})
	if strings.Contains(s, "OLD") || strings.Contains(s, "SECRET") || !strings.Contains(s, `http://\4/`) {
		t.Fatalf("linked:\n%s", s)
	}
}

func TestFBConRotation(t *testing.T) {
	for o, want := range map[int]int{0: 0, 90: 1, 180: 2, 270: 3, -90: 3} {
		if got := FBConRotation(o); got != want {
			t.Errorf("%d: got %d want %d", o, got, want)
		}
	}
}

func TestRunUpdatesIssueAndRotation(t *testing.T) {
	dir := t.TempDir()
	set := &settings.Store{Dir: dir}
	var st settings.Settings
	st.Orientation = 270
	if err := set.Save(st); err != nil {
		t.Fatal(err)
	}
	link := &fakeLink{st: linker.State{Phase: linker.PhaseLinking, Code: "AAAAAA"}}
	var mu sync.Mutex
	pending, reloads := true, 0
	var log bytes.Buffer
	c := &Console{
		Link: link, Settings: set,
		Setup:      func() (bool, string) { mu.Lock(); defer mu.Unlock(); return pending, "d-lite-setup-AB12" },
		IssuePath:  filepath.Join(dir, "issue"),
		RotatePath: filepath.Join(dir, "rotate_all"),
		Reload:     func() error { mu.Lock(); reloads++; mu.Unlock(); return nil },
		Poll:       10 * time.Millisecond,
		Log:        slog.New(slog.NewTextHandler(&log, nil)),
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.Run(ctx)

	waitFile(t, c.IssuePath, "d-lite-setup-AB12")
	waitFile(t, c.RotatePath, "3")
	mu.Lock()
	pending = false
	mu.Unlock()
	waitFile(t, c.IssuePath, "Link code: AAAAAA")
	link.set(linker.State{Phase: linker.PhaseLinking, Code: "BBBBBB"})
	waitFile(t, c.IssuePath, "Link code: BBBBBB")
	st.Orientation = 90
	set.Save(st)
	waitFile(t, c.RotatePath, "1")
	mu.Lock()
	if reloads != 3 {
		t.Errorf("reloads %d, want 3 (one per message change)", reloads)
	}
	mu.Unlock()
	if strings.Contains(log.String(), "BBBBBB") {
		t.Error("link code logged")
	}
}

func waitFile(t *testing.T, path, want string) {
	t.Helper()
	for range 300 {
		if b, err := os.ReadFile(path); err == nil && strings.Contains(string(b), want) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	b, _ := os.ReadFile(path)
	t.Fatalf("%s: want %q, have %q", path, want, b)
}
