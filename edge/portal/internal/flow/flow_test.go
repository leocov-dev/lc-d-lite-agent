package flow

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"lcdcr/edge/portal/internal/nm"
	"lcdcr/edge/portal/internal/register"
	"lcdcr/edge/portal/internal/state"
	"lcdcr/edge/portal/internal/timesync"
)

const (
	devUUID  = "3f2b8c1e-9a4d-4e7b-8c2a-1d5e6f7a8b9c"
	password = "wifi-secret-77"
	code     = "QRST-5678"
	token    = "dt_TOKENtokenTOKENtokenTOKENtokenTOKENtok"
)

type fakeServer struct {
	probeErr, regErr error
	upgradeTo        string // Probe of an http:// base returns this base
	got              register.Request
	gotBase          string
}

func (s *fakeServer) Probe(_ context.Context, base string) (string, error) {
	if s.upgradeTo != "" && strings.HasPrefix(base, "http://") {
		return s.upgradeTo, s.probeErr
	}
	return base, s.probeErr
}
func (s *fakeServer) Register(_ context.Context, base string, r register.Request) (*register.Response, error) {
	s.got, s.gotBase = r, base
	if s.regErr != nil {
		return nil, s.regErr
	}
	return &register.Response{DeviceUUID: r.DeviceUUID, DeviceToken: token, APIBaseURL: "https://k/api/v1",
		MQTT: json.RawMessage(`{"url":"mqtts://k"}`), Config: json.RawMessage(`{"config_version":1}`)}, nil
}

type neverSynced struct{}

func (neverSynced) Synced(context.Context) (bool, error) { return false, nil }

type harness struct {
	f     *Flow
	wifi  *nm.Fake
	srv   *fakeServer
	store *state.Store
	logs  *bytes.Buffer
}

func newHarness(t *testing.T, clock timesync.Checker) *harness {
	h := &harness{wifi: &nm.Fake{Networks: []nm.Network{{SSID: "Home", Signal: 80, Security: nm.SecWPAPSK}}},
		srv: &fakeServer{}, store: &state.Store{Dir: t.TempDir()}, logs: &bytes.Buffer{}}
	sec := func(ssid string) (string, bool) {
		for _, n := range h.wifi.Networks {
			if n.SSID == ssid {
				return n.Security, true
			}
		}
		return "", false
	}
	h.f = New(Deps{WiFi: h.wifi, Clock: clock, Server: h.srv, Store: h.store,
		Log:        slog.New(slog.NewTextHandler(h.logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		DeviceUUID: devUUID, HardwareModel: "raspberry-pi-zero-2-w", SoftwareVersion: "0.1.0", APSSID: "Kiosk-Setup-AB12",
		Security: sec, TimeTimeout: 50 * time.Millisecond, TimePoll: 10 * time.Millisecond})
	return h
}

func form() Form {
	return Form{Name: "Lobby", SSID: "Home", Password: password, ServerURL: "https://kiosk.example.com", PairingCode: strings.ToLower(code)}
}

func (h *harness) wait(t *testing.T) Status {
	t.Helper()
	for range 200 {
		if st := h.f.Status(); st.Phase == Failed || st.Phase == Done {
			return st
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("flow did not finish")
	return Status{}
}

func (h *harness) assertNoSecretsLogged(t *testing.T) {
	t.Helper()
	logs := strings.ToUpper(h.logs.String())
	for _, s := range []string{password, code, token, "QRST5678"} {
		if strings.Contains(logs, strings.ToUpper(s)) {
			t.Errorf("secret %q in logs:\n%s", s, h.logs)
		}
	}
}

func TestSuccess(t *testing.T) {
	h := newHarness(t, timesync.Always{})
	if err := h.f.Submit(form()); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.Phase != Done {
		t.Fatalf("status %+v", st)
	}
	select {
	case <-h.f.Done():
	default:
		t.Fatal("Done not closed")
	}
	want := []string{"stop-ap", "connect-candidate", "promote-candidate", "delete-ap"}
	if got := h.wifi.CallLog(); !slices.Equal(got, want) {
		t.Errorf("calls %v want %v", got, want)
	}
	if h.srv.got.PairingCode != code || h.srv.got.DeviceName != "Lobby" || h.srv.got.DeviceUUID != devUUID {
		t.Errorf("register request %+v", h.srv.got)
	}
	if !h.store.Complete() {
		t.Error("not marked complete")
	}
	if _, err := os.Stat(filepath.Join(h.store.Dir, "ssh")); !os.IsNotExist(err) {
		t.Error("ssh dir created without keys")
	}
	tok, _ := os.ReadFile(filepath.Join(h.store.Dir, "identity/device_token"))
	if strings.TrimSpace(string(tok)) != token {
		t.Error("token not saved")
	}
	if h.wifi.Client == nil || h.wifi.Client.Password != password {
		t.Error("wifi not promoted")
	}
	if err := h.f.Submit(form()); !errors.Is(err, ErrBusy) {
		t.Errorf("resubmit after done: %v", err)
	}
	h.assertNoSecretsLogged(t)
}

func TestSSHKeysSaved(t *testing.T) {
	h := newHarness(t, timesync.Always{})
	in := form()
	key := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGQ0Yjc5MjM0ZmQ0YjE0NGY1ZGY2MGE2YjlhNzM2M2Iy"
	in.SSHKeys = "\r\n  " + key + " me@laptop\r\n"
	if err := h.f.Submit(in); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.Phase != Done {
		t.Fatalf("status %+v", st)
	}
	got, err := os.ReadFile(filepath.Join(h.store.Dir, "ssh/authorized_keys"))
	if err != nil || string(got) != key+" me@laptop\n" {
		t.Fatalf("authorized_keys %q %v", got, err)
	}
}

func TestFailuresRollBackAndKeepConfig(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*harness)
		clock timesync.Checker
		msg   string
	}{
		{"wifi not found", func(h *harness) { h.wifi.ConnectErr = fmt.Errorf("%w: nmcli", nm.ErrNetworkNotFound) }, timesync.Always{}, "was not found"},
		{"wrong password", func(h *harness) { h.wifi.ConnectErr = fmt.Errorf("%w: nmcli", nm.ErrAuthFailed) }, timesync.Always{}, "wrong password"},
		{"no ntp", func(*harness) {}, neverSynced{}, "network time"},
		{"clock behind", func(h *harness) {
			h.srv.probeErr = &register.NetError{Kind: register.NetClock, Err: errors.New("x509")}
		}, timesync.Always{}, "Waiting for network time"},
		{"dns", func(h *harness) { h.srv.probeErr = &register.NetError{Kind: register.NetDNS, Err: errors.New("dns")} }, timesync.Always{}, "could not be resolved"},
		{"code used", func(h *harness) { h.srv.regErr = &register.APIError{Status: 409, Code: "pairing_code_used"} }, timesync.Always{}, "already used"},
		{"code expired", func(h *harness) { h.srv.regErr = &register.APIError{Status: 410, Code: "pairing_code_expired"} }, timesync.Always{}, "expired"},
		{"code invalid", func(h *harness) { h.srv.regErr = &register.APIError{Status: 403, Code: "pairing_code_invalid"} }, timesync.Always{}, "not recognised"},
		{"rate limited", func(h *harness) {
			h.srv.regErr = &register.APIError{Status: 429, Code: "rate_limited", RetryAfterS: 30}
		}, timesync.Always{}, "Wait 30 seconds"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t, c.clock)
			c.setup(h)
			if err := h.f.Submit(form()); err != nil {
				t.Fatal(err)
			}
			st := h.wait(t)
			if st.Phase != Failed || !strings.Contains(st.Error, c.msg) {
				t.Fatalf("status %+v, want error containing %q", st, c.msg)
			}
			calls := h.wifi.CallLog()
			if n := len(calls); n < 2 || calls[n-2] != "delete-candidate" || calls[n-1] != "start-ap" {
				t.Errorf("no rollback: %v", calls)
			}
			if slices.Contains(calls, "promote-candidate") || h.store.Complete() {
				t.Error("config changed on failure")
			}
			if _, err := os.Stat(filepath.Join(h.store.Dir, "identity/device_token")); err == nil {
				t.Error("token written on failure")
			}
			// Retry allowed after failure.
			h.srv.regErr, h.srv.probeErr, h.wifi.ConnectErr = nil, nil, nil
			if err := h.f.Submit(form()); err != nil {
				t.Errorf("retry: %v", err)
			}
			h.wait(t)
			h.assertNoSecretsLogged(t)
		})
	}
}

func TestHTTPServerSkipsTimeGate(t *testing.T) {
	h := newHarness(t, neverSynced{})
	in := form()
	in.ServerURL = "http://192.168.1.5:8080"
	if err := h.f.Submit(in); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.Phase != Done {
		t.Fatalf("status %+v", st)
	}
}

func TestHTTPSUpgradeWaitsForTimeAndRegistersOverHTTPS(t *testing.T) {
	h := newHarness(t, timesync.Always{})
	h.srv.upgradeTo = "https://kiosk.example.com"
	in := form()
	in.ServerURL = "http://kiosk.example.com"
	if err := h.f.Submit(in); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.Phase != Done {
		t.Fatalf("status %+v", st)
	}
	if h.srv.gotBase != "https://kiosk.example.com" {
		t.Fatalf("registered at %q", h.srv.gotBase)
	}

	// The upgraded URL needs the clock like any https URL.
	h = newHarness(t, neverSynced{})
	h.srv.upgradeTo = "https://kiosk.example.com"
	if err := h.f.Submit(in); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.Phase != Failed || !strings.Contains(st.Error, "network time") {
		t.Fatalf("status %+v", st)
	}
	if h.srv.gotBase != "" {
		t.Fatal("registered before time sync")
	}
}

func TestValidation(t *testing.T) {
	h := newHarness(t, timesync.Always{})
	bad := []func(*Form){
		func(f *Form) { f.Name = "  " },
		func(f *Form) { f.Name = strings.Repeat("x", 65) },
		func(f *Form) { f.PairingCode = "ABC" },
		func(f *Form) { f.PairingCode = "ABCD-123I" }, // I is not Crockford
		func(f *Form) { f.ServerURL = "ftp://k" },
		func(f *Form) { f.Password = "short" },
		func(f *Form) { f.SSID = "" },
		func(f *Form) { f.SSHKeys = "not a key" },
	}
	for i, mod := range bad {
		in := form()
		mod(&in)
		var ve *ValidationError
		if err := h.f.Submit(in); !errors.As(err, &ve) {
			t.Errorf("[%d] got %v", i, err)
		}
	}
	if len(h.wifi.CallLog()) != 0 {
		t.Error("validation failure touched Wi-Fi")
	}
	// Unscanned network with a password is treated as WPA-PSK.
	in := form()
	in.SSID = "Hidden"
	if err := h.f.Submit(in); err != nil {
		t.Fatal(err)
	}
	h.wait(t)
	if h.wifi.Client == nil || h.wifi.Client.KeyMgmt != nm.SecWPAPSK {
		t.Errorf("hidden network creds %+v", h.wifi.Client)
	}
}

func TestNormalizePairingCode(t *testing.T) {
	for in, want := range map[string]string{
		"ABCD-1234": "ABCD-1234", "abcd1234": "ABCD-1234", " abcd 1234 ": "ABCD-1234", "ab-cd-12-34": "ABCD-1234",
	} {
		if got, ok := NormalizePairingCode(in); !ok || got != want {
			t.Errorf("%q: got %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "ABC1234", "ABCD12345", "ABCD-123I", "ABCD_1234"} {
		if got, ok := NormalizePairingCode(in); ok {
			t.Errorf("%q: accepted as %q", in, got)
		}
	}
}

func TestDashlessCodeSentWithDash(t *testing.T) {
	h := newHarness(t, timesync.Always{})
	in := form()
	in.PairingCode = "qrst5678"
	if err := h.f.Submit(in); err != nil {
		t.Fatal(err)
	}
	h.wait(t)
	if h.srv.got.PairingCode != code {
		t.Errorf("sent %q", h.srv.got.PairingCode)
	}
}

func TestWiFiKeptAfterPairingFailure(t *testing.T) {
	h := newHarness(t, timesync.Always{})
	h.srv.regErr = &register.APIError{Status: 410, Code: "pairing_code_expired"}
	if err := h.f.Submit(form()); err != nil {
		t.Fatal(err)
	}
	h.wait(t)
	pre, saved := h.f.Prefill(), h.f.SavedPassword("Home")
	if !saved || pre.SSID != "Home" || pre.Password != "" || pre.PairingCode != "" || pre.ServerURL != form().ServerURL {
		t.Fatalf("prefill %+v saved=%v", pre, saved)
	}
	h.srv.regErr = nil
	in := form()
	in.Password = ""
	if err := h.f.Submit(in); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.Phase != Done {
		t.Fatalf("status %+v", st)
	}
	if c := h.wifi.Client; c == nil || c.Password != password || c.KeyMgmt != nm.SecWPAPSK {
		t.Fatalf("client %+v", c)
	}
	h.assertNoSecretsLogged(t)
}

func TestServerFailureKeepsCode(t *testing.T) {
	h := newHarness(t, timesync.Always{})
	h.srv.probeErr = &register.NetError{Kind: register.NetDNS, Err: errors.New("dns")}
	h.f.Submit(form())
	h.wait(t)
	if pre := h.f.Prefill(); pre.PairingCode != code {
		t.Errorf("code %q", pre.PairingCode)
	}
}

func TestWrongPasswordNotSaved(t *testing.T) {
	h := newHarness(t, timesync.Always{})
	h.wifi.ConnectErr = fmt.Errorf("%w: nmcli", nm.ErrAuthFailed)
	h.f.Submit(form())
	h.wait(t)
	if h.f.SavedPassword("Home") {
		t.Error("password that failed to join was kept")
	}
}
