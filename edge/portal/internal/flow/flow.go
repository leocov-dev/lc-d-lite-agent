// Package flow runs commissioning in exclusive AP-only mode:
//
//	AP down -> join candidate Wi-Fi -> save timezone, admin password, SSH
//	keys -> promote Wi-Fi profile -> mark complete -> delete AP.
//
// Any failure deletes the candidate profile, brings the AP back, and keeps
// the last working config. Secrets (Wi-Fi and admin passwords) are held in
// memory only and never logged. After a failed attempt the form is refilled
// from memory (without passwords), and Wi-Fi credentials that joined
// successfully are reused when the password field is left empty.
//
// DAKboard linking is not part of setup: once the marker is written,
// d-lite-agent shows a link code on the display.
package flow

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"lcdcr/edge/portal/internal/nm"
	"lcdcr/edge/portal/internal/passwd"
	"lcdcr/edge/portal/internal/sshkeys"
	"lcdcr/edge/portal/internal/state"
)

type Phase int

const (
	Idle Phase = iota
	Working
	Failed
	Done
)

type Status struct {
	Phase Phase
	Step  string
	Error string // installer-facing message when Phase == Failed
}

// Form is what the installer submitted.
type Form struct {
	SSID          string
	Password      string
	Timezone      string // IANA name; "" keeps UTC
	AdminPassword string // optional; sets the console and management portal password
	AdminConfirm  string
	SSHKeys       string // optional authorized_keys lines for the admin login
}

type Deps struct {
	WiFi   nm.WiFi
	Store  *state.Store
	Log    *slog.Logger
	APSSID string
	// Security returns the key management for a scanned SSID.
	Security func(ssid string) (string, bool)
	// ValidTimezone reports whether tz is a known IANA name.
	ValidTimezone func(tz string) bool
	// Apply hooks run after the files are saved; failures are logged only
	// (the files are applied again at boot).
	ApplyTimezone      func(tz string) error
	ApplyAdminPassword func() error
	WiFiTimeout        time.Duration // default 30s
}

type Flow struct {
	d     Deps
	mu    sync.Mutex
	st    Status
	done  chan struct{}
	last  Form            // last submission, passwords always empty
	saved *nm.Credentials // last credentials that joined the network
}

func New(d Deps) *Flow {
	if d.WiFiTimeout == 0 {
		d.WiFiTimeout = 30 * time.Second
	}
	return &Flow{d: d, done: make(chan struct{})}
}

func (f *Flow) Status() Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.st
}

// Done is closed after commissioning succeeds.
func (f *Flow) Done() <-chan struct{} { return f.done }

// Prefill returns the form to show after a failed attempt (zero before the
// first one). Passwords are always empty; see SavedPassword.
func (f *Flow) Prefill() Form {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.last
}

// SavedPassword reports whether an empty password field reuses a verified
// password for ssid.
func (f *Flow) SavedPassword(ssid string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.saved != nil && f.saved.SSID == ssid && f.saved.Password != ""
}

func (f *Flow) set(st Status) {
	f.mu.Lock()
	f.st = st
	f.mu.Unlock()
}

func (f *Flow) step(s string) {
	f.d.Log.Info("commissioning step", "step", s)
	f.set(Status{Phase: Working, Step: s})
}

var ErrBusy = errors.New("setup is already running")

// MinAdminPassword is the shortest admin password accepted.
const MinAdminPassword = 8

// ValidationError is shown next to the form; nothing was changed.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

type prepared struct {
	creds     nm.Credentials
	tz        string
	adminHash string
	sshKeys   []string
}

func (f *Flow) validate(in Form) (*prepared, error) {
	p := &prepared{tz: strings.TrimSpace(in.Timezone)}
	if p.tz != "" && f.d.ValidTimezone != nil && !f.d.ValidTimezone(p.tz) {
		return nil, &ValidationError{fmt.Sprintf("Unknown timezone %q.", p.tz)}
	}
	if in.AdminPassword != "" || in.AdminConfirm != "" {
		if len(in.AdminPassword) < MinAdminPassword {
			return nil, &ValidationError{fmt.Sprintf("Admin password must be at least %d characters.", MinAdminPassword)}
		}
		if in.AdminPassword != in.AdminConfirm {
			return nil, &ValidationError{"The admin passwords do not match."}
		}
	}
	var err error
	if p.sshKeys, err = sshkeys.Parse(in.SSHKeys); err != nil {
		return nil, &ValidationError{capitalize(err.Error()) + "."}
	}
	if in.Password == "" {
		f.mu.Lock()
		saved := f.saved
		f.mu.Unlock()
		if saved != nil && saved.SSID == in.SSID && saved.Password != "" {
			p.creds = *saved
		}
	}
	if p.creds.SSID == "" {
		sec, known := "", false
		if f.d.Security != nil {
			sec, known = f.d.Security(in.SSID)
		}
		if !known { // hidden or not yet scanned: infer from the password
			sec = nm.SecOpen
			if in.Password != "" {
				sec = nm.SecWPAPSK
			}
		}
		p.creds = nm.Credentials{SSID: in.SSID, Password: in.Password, KeyMgmt: sec}
		if err := nm.ValidateCredentials(p.creds); err != nil {
			return nil, &ValidationError{capitalize(err.Error()) + "."}
		}
	}
	if in.AdminPassword != "" {
		if p.adminHash, err = passwd.Hash(in.AdminPassword); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// Submit validates the form and starts commissioning in the background.
func (f *Flow) Submit(in Form) error {
	p, err := f.validate(in)
	if err != nil {
		return err
	}
	f.mu.Lock()
	if f.st.Phase == Working || f.st.Phase == Done {
		f.mu.Unlock()
		return ErrBusy
	}
	f.st = Status{Phase: Working, Step: "Starting"}
	f.last = Form{SSID: p.creds.SSID, Timezone: p.tz, SSHKeys: in.SSHKeys}
	f.mu.Unlock()
	go f.run(p)
	return nil
}

func (f *Flow) run(p *prepared) {
	ctx := context.Background()
	log := f.d.Log
	fail := func(msg string, err error) {
		log.Warn("commissioning failed, restoring setup network", "error", err)
		if e := f.d.WiFi.DeleteCandidate(ctx); e != nil {
			log.Error("delete candidate profile", "error", e)
		}
		if e := f.d.WiFi.StartAP(ctx, f.d.APSSID); e != nil {
			log.Error("restart setup AP", "error", e)
		}
		f.set(Status{Phase: Failed, Error: msg})
	}

	f.step("Connecting to Wi-Fi")
	if err := f.d.WiFi.StopAP(ctx); err != nil {
		log.Warn("stop setup AP", "error", err)
	}
	if err := f.d.WiFi.ConnectCandidate(ctx, p.creds, f.d.WiFiTimeout); err != nil {
		fail(wifiMessage(p.creds.SSID, err), err)
		return
	}
	creds := p.creds
	f.mu.Lock()
	f.saved = &creds
	f.mu.Unlock()

	f.step("Saving")
	if p.tz != "" {
		if err := f.d.Store.SaveTimezone(p.tz); err != nil {
			fail("Joined the Wi-Fi, but saving the timezone failed. Try again.", err)
			return
		}
	}
	if p.adminHash != "" {
		if err := f.d.Store.SaveAdminPasswordHash(p.adminHash); err != nil {
			fail("Joined the Wi-Fi, but saving the admin password failed. Try again.", err)
			return
		}
	}
	// Empty field keeps any keys already on the device (recommissioning).
	if len(p.sshKeys) > 0 {
		if err := f.d.Store.SaveSSHKeys(p.sshKeys); err != nil {
			fail("Joined the Wi-Fi, but saving the SSH keys failed. Try again.", err)
			return
		}
	}
	if err := f.d.WiFi.PromoteCandidate(ctx); err != nil {
		fail("Joined the Wi-Fi, but saving the Wi-Fi profile failed. Try again.", err)
		return
	}
	if err := f.d.Store.MarkComplete(); err != nil {
		fail("Joined the Wi-Fi, but saving the configuration failed. Try again.", err)
		return
	}
	if err := f.d.WiFi.DeleteAP(ctx); err != nil {
		log.Warn("delete setup AP profile", "error", err)
	}
	if p.tz != "" && f.d.ApplyTimezone != nil {
		if err := f.d.ApplyTimezone(p.tz); err != nil {
			log.Warn("apply timezone", "error", err)
		}
	}
	if p.adminHash != "" && f.d.ApplyAdminPassword != nil {
		if err := f.d.ApplyAdminPassword(); err != nil {
			log.Warn("apply admin password", "error", err)
		}
	}
	log.Info("commissioning complete")
	f.set(Status{Phase: Done, Step: "Done"})
	close(f.done)
}

func wifiMessage(ssid string, err error) string {
	switch {
	case errors.Is(err, nm.ErrNetworkNotFound):
		return fmt.Sprintf("Wi-Fi network %q was not found. Check the name and that it is in range.", ssid)
	case errors.Is(err, nm.ErrAuthFailed):
		return fmt.Sprintf("Could not join %q: wrong password.", ssid)
	}
	return fmt.Sprintf("Could not join Wi-Fi network %q.", ssid)
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
