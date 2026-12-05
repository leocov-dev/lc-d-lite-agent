// Package linker runs the DAKboard device lifecycle:
//
//	no identity -> show a link code, poll until it is entered, save identity
//	identity    -> check in now and every CheckInInterval
//	               assigned:          keep showing display_url (save if changed)
//	               unassigned / 401:  forget identity, back to linking
//	               network/5xx error: keep everything, retry with backoff
//
// A DAKboard outage never clears the identity or blanks the screen.
package linker

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"sync"
	"time"

	"lcdcr/edge/agent/internal/backoff"
	"lcdcr/edge/agent/internal/dakboard"
)

// Phase is the device's registration phase.
type Phase string

const (
	PhaseStarting Phase = "starting"
	PhaseLinking  Phase = "linking" // Code is set when one has been issued
	PhaseLinked   Phase = "linked"  // DisplayURL is set
)

// State is a snapshot for the display and status page. It holds the link code
// and display URL: expose it on localhost only.
type State struct {
	Phase       Phase     `json:"phase"`
	Code        string    `json:"code,omitempty"`
	CodeExpires time.Time `json:"code_expires,omitzero"`
	DisplayURL  string    `json:"display_url,omitempty"`
	LastCheckIn time.Time `json:"last_check_in,omitzero"`
	LastError   string    `json:"last_error,omitempty"`
}

// API is the subset of dakboard.Client the linker uses.
type API interface {
	NewLinkCode(ctx context.Context) (string, error)
	PollLink(ctx context.Context, code string) (*dakboard.Identity, error)
	Connect(ctx context.Context, r dakboard.Report) (dakboard.CheckIn, error)
}

// IdentityStore persists the identity.
type IdentityStore interface {
	Load() (*dakboard.Identity, error)
	Save(*dakboard.Identity) error
	Clear() error
}

// Linker drives the lifecycle. Set the fields, then call Run.
type Linker struct {
	API   API
	Store IdentityStore
	// Report returns the device facts for a check-in (no serial/ID).
	Report func() dakboard.Report
	Log    *slog.Logger

	PollInterval    time.Duration // link poll; DAK OS uses 5 s
	CodeLifetime    time.Duration // new code after this; DAK OS page gives up after ~15 min
	CheckInInterval time.Duration
	RetryBase       time.Duration // first retry after an error; doubles up to RetryMax
	RetryMax        time.Duration

	mu      sync.Mutex
	state   State
	changed chan struct{} // closed and replaced on every state change
	relink  chan struct{} // Relink requests (buffered, 1)
}

// Relink forgets the stored identity and starts a new link code, as if the
// device had been removed from the account. Safe to call at any time.
func (l *Linker) Relink() {
	l.init()
	select {
	case l.relink <- struct{}{}:
	default:
	}
}

func (l *Linker) init() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.changed == nil {
		l.changed = make(chan struct{})
		l.state.Phase = PhaseStarting
	}
	if l.relink == nil {
		l.relink = make(chan struct{}, 1)
	}
	if l.Log == nil {
		l.Log = slog.Default()
	}
}

// State returns the current state and a channel closed on the next change.
func (l *Linker) State() (State, <-chan struct{}) {
	l.init()
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.state, l.changed
}

func (l *Linker) update(f func(*State)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	old := l.state
	f(&l.state)
	if l.state != old {
		close(l.changed)
		l.changed = make(chan struct{})
	}
}

// Run blocks until ctx is cancelled.
func (l *Linker) Run(ctx context.Context) error {
	l.init()
	for ctx.Err() == nil {
		id, err := l.Store.Load()
		if err != nil {
			// Corrupt or unreadable: relinking is the only way out.
			l.Log.Error("stored DAKboard identity unusable; relinking", "error", err)
			if err := l.Store.Clear(); err != nil {
				l.Log.Error("clear identity", "error", err)
			}
			id = nil
		}
		if id == nil {
			if id = l.link(ctx); id == nil {
				break
			}
		}
		l.serve(ctx, id)
	}
	return ctx.Err()
}

// link shows codes until one is entered. Returns nil only when ctx ends.
func (l *Linker) link(ctx context.Context) *dakboard.Identity {
	l.update(func(s *State) { *s = State{Phase: PhaseLinking} })
	bo := &backoff.Backoff{Base: l.RetryBase, Max: l.RetryMax}
	for {
		code, err := l.API.NewLinkCode(ctx)
		if err != nil {
			l.Log.Warn("link code request failed", "error", err)
			l.update(func(s *State) { s.Code, s.LastError = "", err.Error() })
			if !sleep(ctx, bo.Next()) {
				return nil
			}
			continue
		}
		bo.Reset()
		expires := time.Now().Add(l.CodeLifetime)
		l.Log.Info("link code issued; waiting for it to be entered at dakboard.com")
		l.update(func(s *State) { s.Code, s.CodeExpires, s.LastError = code, expires, "" })
		for time.Now().Before(expires) {
			switch l.wait(ctx, l.PollInterval) {
			case waitDone:
				return nil
			case waitRelink:
				l.Log.Info("relink requested; issuing a new code")
				expires = time.Time{}
				continue
			}
			id, err := l.API.PollLink(ctx, code)
			if err != nil {
				l.Log.Warn("link poll failed", "error", err)
				l.update(func(s *State) { s.LastError = err.Error() })
				continue
			}
			if id == nil {
				l.update(func(s *State) { s.LastError = "" })
				continue
			}
			if err := l.Store.Save(id); err != nil {
				// Keep going in memory; the next boot links again.
				l.Log.Error("save DAKboard identity", "error", err)
			}
			l.Log.Info("linked to a DAKboard account")
			return id
		}
		l.Log.Info("link code expired; issuing a new one")
	}
}

// serve checks in until the device is unassigned, its credentials are
// rejected, or ctx ends.
func (l *Linker) serve(ctx context.Context, id *dakboard.Identity) {
	l.update(func(s *State) { *s = State{Phase: PhaseLinked, DisplayURL: id.DisplayURL} })
	bo := &backoff.Backoff{Base: l.RetryBase, Max: l.RetryMax}
	for {
		rep := l.Report()
		rep.Serial, rep.ID = id.Serial, id.ID
		rep.Config = maps.Clone(rep.Config)
		if rep.Config == nil {
			rep.Config = map[string]any{}
		}
		rep.Config["private_url"] = id.DisplayURL
		res, err := l.API.Connect(ctx, rep)
		switch {
		case ctx.Err() != nil:
			return
		case errors.Is(err, dakboard.ErrInvalidCredentials):
			l.Log.Warn("DAKboard rejected this device's credentials; relinking")
			l.forget()
			return
		case err != nil:
			d := min(bo.Next(), l.CheckInInterval)
			l.Log.Warn("check-in failed; keeping current display", "error", err, "retry_in", d.Round(time.Second))
			l.update(func(s *State) { s.LastError = err.Error() })
			switch l.wait(ctx, d) {
			case waitDone:
				return
			case waitRelink:
				l.Log.Info("relink requested")
				l.forget()
				return
			}
			continue
		case !res.Assigned:
			l.Log.Info("device was removed from the DAKboard account; relinking")
			l.forget()
			return
		}
		bo.Reset()
		if res.DisplayURL != id.DisplayURL {
			l.Log.Info("display URL changed")
			id = &dakboard.Identity{Serial: id.Serial, ID: id.ID, DisplayURL: res.DisplayURL}
			if err := l.Store.Save(id); err != nil {
				l.Log.Error("save DAKboard identity", "error", err)
			}
		}
		now := time.Now()
		l.update(func(s *State) { s.DisplayURL, s.LastCheckIn, s.LastError = id.DisplayURL, now, "" })
		switch l.wait(ctx, l.CheckInInterval) {
		case waitDone:
			return
		case waitRelink:
			l.Log.Info("relink requested")
			l.forget()
			return
		}
	}
}

func (l *Linker) forget() {
	if err := l.Store.Clear(); err != nil {
		l.Log.Error("clear identity", "error", err)
	}
}

type waitResult int

const (
	waitTimer waitResult = iota
	waitDone
	waitRelink
)

// wait sleeps for d, returning early on ctx end or a Relink request.
func (l *Linker) wait(ctx context.Context, d time.Duration) waitResult {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return waitDone
	case <-l.relink:
		return waitRelink
	case <-t.C:
		return waitTimer
	}
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
