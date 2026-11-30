// Package flow runs commissioning in exclusive AP-only mode:
//
//	AP down -> join candidate Wi-Fi -> wait for NTP (https only) -> probe
//	server -> register -> save token + device.json -> promote Wi-Fi profile
//	-> mark complete -> delete AP.
//
// Any failure deletes the candidate profile, brings the AP back, and keeps
// the last working config. Secrets (Wi-Fi password, pairing code, token) are
// held in memory only and never logged. After a failed attempt the form is
// refilled from memory, and Wi-Fi credentials that joined successfully are
// reused when the password field is left empty, so a pairing or server
// problem does not mean typing the Wi-Fi password again.
package flow

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"lcdcr/edge/portal/internal/nm"
	"lcdcr/edge/portal/internal/register"
	"lcdcr/edge/portal/internal/sshkeys"
	"lcdcr/edge/portal/internal/state"
	"lcdcr/edge/portal/internal/timesync"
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
	Name        string
	SSID        string
	Password    string
	ServerURL   string
	PairingCode string
	SSHKeys     string // optional authorized_keys lines for the admin login
}

type Registrar interface {
	Probe(ctx context.Context, base string) (string, error)
	Register(ctx context.Context, base string, r register.Request) (*register.Response, error)
}

type Deps struct {
	WiFi            nm.WiFi
	Clock           timesync.Checker
	Server          Registrar
	Store           *state.Store
	Log             *slog.Logger
	DeviceUUID      string
	HardwareModel   string
	SoftwareVersion string
	APSSID          string
	// Security returns the key management for a scanned SSID.
	Security    func(ssid string) (string, bool)
	WiFiTimeout time.Duration // default 30s
	TimeTimeout time.Duration // default 60s
	TimePoll    time.Duration // default 1s
}

type Flow struct {
	d     Deps
	mu    sync.Mutex
	st    Status
	done  chan struct{}
	last  Form            // last submission, Password always empty
	saved *nm.Credentials // last credentials that joined the network
}

func New(d Deps) *Flow {
	if d.WiFiTimeout == 0 {
		d.WiFiTimeout = 30 * time.Second
	}
	if d.TimeTimeout == 0 {
		d.TimeTimeout = 60 * time.Second
	}
	if d.TimePoll == 0 {
		d.TimePoll = time.Second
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
// first one). Password is always empty; see SavedPassword.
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

var (
	ErrBusy            = errors.New("setup is already running")
	pairingCodePattern = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{8}$`)
)

// NormalizePairingCode uppercases the code, drops spaces and dashes, and
// returns it as XXXX-XXXX. ok is false unless 8 Crockford characters remain.
func NormalizePairingCode(raw string) (string, bool) {
	c := strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, strings.ToUpper(raw))
	if !pairingCodePattern.MatchString(c) {
		return "", false
	}
	return c[:4] + "-" + c[4:], true
}

// ValidationError is shown next to the form; nothing was changed.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

type prepared struct {
	name, base, code string
	creds            nm.Credentials
	sshKeys          []string
}

func (f *Flow) validate(in Form) (*prepared, error) {
	p := &prepared{name: strings.TrimSpace(in.Name)}
	if n := utf8.RuneCountInString(p.name); n < 1 || n > 64 {
		return nil, &ValidationError{"Kiosk name must be 1-64 characters."}
	}
	code, ok := NormalizePairingCode(in.PairingCode)
	if !ok {
		return nil, &ValidationError{"Pairing code must be 8 letters or digits, like ABCD-1234."}
	}
	p.code = code
	base, err := register.NormalizeBaseURL(in.ServerURL)
	if err != nil {
		return nil, &ValidationError{capitalize(err.Error()) + "."}
	}
	p.base = base
	if p.sshKeys, err = sshkeys.Parse(in.SSHKeys); err != nil {
		return nil, &ValidationError{capitalize(err.Error()) + "."}
	}
	if in.Password == "" {
		f.mu.Lock()
		saved := f.saved
		f.mu.Unlock()
		if saved != nil && saved.SSID == in.SSID && saved.Password != "" {
			p.creds = *saved
			return p, nil
		}
	}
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
	f.last = Form{Name: p.name, SSID: p.creds.SSID, ServerURL: in.ServerURL, PairingCode: p.code, SSHKeys: in.SSHKeys}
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
		f.mu.Lock()
		f.st = Status{Phase: Failed, Error: msg}
		var ae *register.APIError
		if errors.As(err, &ae) && strings.HasPrefix(ae.Code, "pairing_code") {
			f.last.PairingCode = "" // needs a new code
		}
		f.mu.Unlock()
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

	// HTTPS needs a correct clock to validate the certificate.
	waitTime := func() bool {
		if !strings.HasPrefix(p.base, "https://") {
			return true
		}
		f.step("Waiting for network time")
		if err := timesync.Wait(ctx, f.d.Clock, f.d.TimeTimeout, f.d.TimePoll); err != nil {
			fail("Connected to Wi-Fi, but network time did not sync. The network may block NTP (UDP port 123).", err)
			return false
		}
		return true
	}
	if !waitTime() {
		return
	}

	f.step("Contacting server")
	base, err := f.d.Server.Probe(ctx, p.base)
	if err != nil {
		fail(serverMessage(p.base, err), err)
		return
	}
	if base != p.base {
		// http:// typed, server redirects to https:// on the same host.
		f.d.Log.Info("server redirects to HTTPS; using it", "server", base)
		p.base = base
		if !waitTime() {
			return
		}
		f.step("Contacting server")
		if _, err := f.d.Server.Probe(ctx, p.base); err != nil {
			fail(serverMessage(p.base, err), err)
			return
		}
	}

	f.step("Registering")
	resp, err := f.d.Server.Register(ctx, p.base, register.Request{
		DeviceUUID:      f.d.DeviceUUID,
		DeviceName:      p.name,
		HardwareModel:   f.d.HardwareModel,
		SoftwareVersion: f.d.SoftwareVersion,
		Capabilities:    register.Capabilities{DisplayWidth: 1920, DisplayHeight: 1080, WiFi: true},
		PairingCode:     p.code,
	})
	p.code = ""
	if err != nil {
		fail(serverMessage(p.base, err), err)
		return
	}

	f.step("Saving")
	if err := f.d.Store.SaveRegistration(resp.DeviceToken, state.Device{
		DeviceUUID: resp.DeviceUUID, DeviceName: p.name, APIBaseURL: resp.APIBaseURL,
		MQTT: resp.MQTT, Config: resp.Config, ServerTime: resp.ServerTime,
	}); err != nil {
		fail("Registered, but saving the configuration failed. Try again.", err)
		return
	}
	// Empty field keeps any keys already on the device (recommissioning).
	if len(p.sshKeys) > 0 {
		if err := f.d.Store.SaveSSHKeys(p.sshKeys); err != nil {
			fail("Registered, but saving the SSH keys failed. Try again.", err)
			return
		}
	}
	if err := f.d.WiFi.PromoteCandidate(ctx); err != nil {
		fail("Registered, but saving the Wi-Fi profile failed. Try again.", err)
		return
	}
	if err := f.d.Store.MarkComplete(); err != nil {
		fail("Registered, but saving the configuration failed. Try again.", err)
		return
	}
	if err := f.d.WiFi.DeleteAP(ctx); err != nil {
		log.Warn("delete setup AP profile", "error", err)
	}
	log.Info("commissioning complete", "device_uuid", f.d.DeviceUUID)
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

func serverMessage(base string, err error) string {
	var ae *register.APIError
	if errors.As(err, &ae) {
		switch ae.Code {
		case "pairing_code_invalid":
			return "Pairing code not recognised. Check the code and try again."
		case "pairing_code_expired":
			return "Pairing code has expired. Create a new code on the server."
		case "pairing_code_used":
			return "Pairing code was already used. Create a new code on the server."
		case "rate_limited":
			if ae.RetryAfterS > 0 {
				return fmt.Sprintf("Too many attempts. Wait %d seconds and try again.", ae.RetryAfterS)
			}
			return "Too many attempts. Wait a few minutes and try again."
		case "validation_failed":
			return "Server rejected the request: " + ae.Message
		}
		return fmt.Sprintf("Server error (%d %s).", ae.Status, ae.Code)
	}
	var re *register.RedirectError
	if errors.As(err, &re) {
		return "Server redirects to " + re.Location + ". Enter that address instead."
	}
	var ne *register.NetError
	if errors.As(err, &ne) {
		switch ne.Kind {
		case register.NetDNS:
			return "Server name could not be resolved. Check the server address."
		case register.NetConnect:
			return "Server refused the connection. Check the address and port."
		case register.NetTimeout:
			return "Server did not respond in time."
		case register.NetClock:
			return "Waiting for network time: the device clock is behind, so the server certificate looks not yet valid. Try again in a minute."
		case register.NetCertExpired:
			return "Server certificate has expired."
		case register.NetCertUntrusted:
			return "Server certificate is not trusted."
		case register.NetCertName:
			return "Server certificate does not match the server address."
		case register.NetNotTLS:
			return "Server did not answer with HTTPS at " + base + "."
		}
	}
	return "Could not reach the server at " + base + "."
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
