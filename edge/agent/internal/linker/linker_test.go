package linker

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"lcdcr/edge/agent/internal/dakboard"
)

var testID = &dakboard.Identity{Serial: "DB226DD4", ID: "345c1136dcbc", DisplayURL: "https://dakboard.com/display/uuid/a"}

type fakeAPI struct {
	mu        sync.Mutex
	codes     int
	polls     int
	linkAfter int // PollLink returns testID on this poll (1-based); 0 = never
	pollErr   error
	connects  []dakboard.Report
	connect   func(n int) (dakboard.CheckIn, error)
}

func (f *fakeAPI) NewLinkCode(ctx context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.codes++
	return "CODE" + string(rune('A'+f.codes-1)), nil
}

func (f *fakeAPI) PollLink(ctx context.Context, code string) (*dakboard.Identity, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.polls++
	if f.pollErr != nil {
		return nil, f.pollErr
	}
	if f.linkAfter > 0 && f.polls >= f.linkAfter {
		return testID, nil
	}
	return nil, nil
}

func (f *fakeAPI) Connect(ctx context.Context, r dakboard.Report) (dakboard.CheckIn, error) {
	f.mu.Lock()
	f.connects = append(f.connects, r)
	n := len(f.connects)
	f.mu.Unlock()
	return f.connect(n)
}

type memStore struct {
	mu      sync.Mutex
	id      *dakboard.Identity
	loadErr error
	saves   int
	clears  int
}

func (m *memStore) Load() (*dakboard.Identity, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.loadErr != nil {
		err := m.loadErr
		m.loadErr = nil
		return nil, err
	}
	return m.id, nil
}
func (m *memStore) Save(id *dakboard.Identity) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := *id
	m.id = &c
	m.saves++
	return nil
}
func (m *memStore) Clear() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.id = nil
	m.clears++
	return nil
}

func newLinker(api API, store IdentityStore, log *bytes.Buffer) *Linker {
	return &Linker{
		API: api, Store: store,
		Report: func() dakboard.Report {
			return dakboard.Report{Release: "0.01", Config: map[string]any{"timezone": "UTC"}}
		},
		Log:             slog.New(slog.NewTextHandler(log, nil)),
		PollInterval:    time.Millisecond,
		CodeLifetime:    20 * time.Millisecond,
		CheckInInterval: time.Hour,
		RetryBase:       time.Millisecond,
		RetryMax:        5 * time.Millisecond,
	}
}

// waitFor runs l until cond(state) holds, then stops it.
func waitFor(t *testing.T, l *Linker, cond func(State) bool) State {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() { l.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	for {
		s, ch := l.State()
		if cond(s) {
			return s
		}
		select {
		case <-ch:
		case <-ctx.Done():
			t.Fatalf("timed out; last state %+v", s)
		}
	}
}

func assigned(int) (dakboard.CheckIn, error) {
	return dakboard.CheckIn{Assigned: true, DisplayURL: testID.DisplayURL}, nil
}

func TestLinkThenCheckIn(t *testing.T) {
	api := &fakeAPI{linkAfter: 3, connect: assigned}
	store := &memStore{}
	var log bytes.Buffer
	l := newLinker(api, store, &log)
	s := waitFor(t, l, func(s State) bool { return !s.LastCheckIn.IsZero() })
	if s.Phase != PhaseLinked || s.DisplayURL != testID.DisplayURL || s.Code != "" {
		t.Fatalf("state %+v", s)
	}
	if store.id == nil || *store.id != *testID {
		t.Fatalf("stored %+v", store.id)
	}
	r := api.connects[0]
	if r.Serial != testID.Serial || r.ID != testID.ID || r.Config["private_url"] != testID.DisplayURL || r.Config["timezone"] != "UTC" {
		t.Fatalf("report %+v", r)
	}
	for _, secret := range []string{testID.Serial, testID.ID, testID.DisplayURL, "CODEA"} {
		if strings.Contains(log.String(), secret) {
			t.Fatalf("log leaks %q:\n%s", secret, log.String())
		}
	}
}

func TestCodeRotatesOnExpiry(t *testing.T) {
	api := &fakeAPI{connect: assigned} // never linked
	l := newLinker(api, &memStore{}, &bytes.Buffer{})
	s := waitFor(t, l, func(s State) bool { return s.Code == "CODEC" })
	if s.Phase != PhaseLinking {
		t.Fatalf("state %+v", s)
	}
}

func TestPollErrorKeepsCode(t *testing.T) {
	api := &fakeAPI{pollErr: errors.New("net down"), connect: assigned}
	l := newLinker(api, &memStore{}, &bytes.Buffer{})
	l.CodeLifetime = time.Hour
	s := waitFor(t, l, func(s State) bool { return s.LastError != "" })
	if s.Code != "CODEA" || s.Phase != PhaseLinking {
		t.Fatalf("state %+v", s)
	}
}

func TestUnassignedRelinks(t *testing.T) {
	api := &fakeAPI{connect: func(int) (dakboard.CheckIn, error) { return dakboard.CheckIn{}, nil }}
	store := &memStore{id: testID}
	l := newLinker(api, store, &bytes.Buffer{})
	s := waitFor(t, l, func(s State) bool { return s.Phase == PhaseLinking && s.Code != "" })
	if store.id != nil || store.clears != 1 || s.DisplayURL != "" {
		t.Fatalf("store %+v clears %d state %+v", store.id, store.clears, s)
	}
}

func TestBadCredentialsRelink(t *testing.T) {
	api := &fakeAPI{connect: func(int) (dakboard.CheckIn, error) { return dakboard.CheckIn{}, dakboard.ErrInvalidCredentials }}
	store := &memStore{id: testID}
	l := newLinker(api, store, &bytes.Buffer{})
	waitFor(t, l, func(s State) bool { return s.Phase == PhaseLinking && s.Code != "" })
	if store.id != nil {
		t.Fatal("identity kept after 401")
	}
}

func TestOutageKeepsIdentity(t *testing.T) {
	api := &fakeAPI{connect: func(n int) (dakboard.CheckIn, error) {
		if n < 4 {
			return dakboard.CheckIn{}, &dakboard.HTTPError{Status: 503}
		}
		return assigned(n)
	}}
	store := &memStore{id: testID}
	l := newLinker(api, store, &bytes.Buffer{})
	s := waitFor(t, l, func(s State) bool { return !s.LastCheckIn.IsZero() })
	if store.clears != 0 || store.id == nil || s.DisplayURL != testID.DisplayURL || len(api.connects) != 4 {
		t.Fatalf("clears %d id %v state %+v connects %d", store.clears, store.id, s, len(api.connects))
	}
}

func TestDisplayURLChangeSaved(t *testing.T) {
	api := &fakeAPI{connect: func(int) (dakboard.CheckIn, error) {
		return dakboard.CheckIn{Assigned: true, DisplayURL: "https://dakboard.com/display/uuid/b"}, nil
	}}
	store := &memStore{id: testID}
	l := newLinker(api, store, &bytes.Buffer{})
	s := waitFor(t, l, func(s State) bool { return !s.LastCheckIn.IsZero() })
	if s.DisplayURL != "https://dakboard.com/display/uuid/b" || store.id.DisplayURL != s.DisplayURL || store.saves != 1 {
		t.Fatalf("state %+v store %+v saves %d", s, store.id, store.saves)
	}
}

func TestCorruptIdentityRelinks(t *testing.T) {
	api := &fakeAPI{connect: assigned}
	store := &memStore{loadErr: errors.New("garbage")}
	l := newLinker(api, store, &bytes.Buffer{})
	waitFor(t, l, func(s State) bool { return s.Phase == PhaseLinking && s.Code != "" })
	if store.clears != 1 {
		t.Fatalf("clears %d", store.clears)
	}
}

func TestRelinkWhileLinked(t *testing.T) {
	api := &fakeAPI{connect: assigned}
	store := &memStore{id: testID}
	l := newLinker(api, store, &bytes.Buffer{})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() { l.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	for {
		s, ch := l.State()
		if !s.LastCheckIn.IsZero() {
			break
		}
		select {
		case <-ch:
		case <-ctx.Done():
			t.Fatal("never checked in")
		}
	}
	l.Relink()
	for {
		s, ch := l.State()
		if s.Phase == PhaseLinking && s.Code != "" {
			break
		}
		select {
		case <-ch:
		case <-ctx.Done():
			t.Fatalf("no relink; state %+v", s)
		}
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.id != nil || store.clears != 1 {
		t.Fatalf("store %+v clears %d", store.id, store.clears)
	}
}

func TestRelinkWhileLinkingIssuesNewCode(t *testing.T) {
	api := &fakeAPI{connect: assigned}
	l := newLinker(api, &memStore{}, &bytes.Buffer{})
	l.CodeLifetime = time.Hour
	l.PollInterval = 10 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() { l.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	for {
		s, ch := l.State()
		if s.Code == "CODEA" {
			break
		}
		select {
		case <-ch:
		case <-ctx.Done():
			t.Fatal("no first code")
		}
	}
	l.Relink()
	for {
		s, ch := l.State()
		if s.Code == "CODEB" {
			return
		}
		select {
		case <-ch:
		case <-ctx.Done():
			t.Fatalf("no new code; state %+v", s)
		}
	}
}
