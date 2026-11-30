package web

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"lcdcr/edge/portal/internal/flow"
	"lcdcr/edge/portal/internal/nm"
	"lcdcr/edge/portal/internal/register"
	"lcdcr/edge/portal/internal/state"
	"lcdcr/edge/portal/internal/timesync"
)

type env struct {
	srv  *httptest.Server
	wifi *nm.Fake
	reg  *fakeRegistrar
	sc   *Scanner
}

type fakeRegistrar struct{ err error }

func (r *fakeRegistrar) Probe(_ context.Context, base string) (string, error) { return base, nil }
func (r *fakeRegistrar) Register(_ context.Context, _ string, req register.Request) (*register.Response, error) {
	if r.err != nil {
		return nil, r.err
	}
	return &register.Response{DeviceUUID: req.DeviceUUID, DeviceToken: "dt_x", APIBaseURL: "http://k/api/v1"}, nil
}

func newEnv(t *testing.T, scan bool, nets ...nm.Network) *env {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	e := &env{wifi: &nm.Fake{Networks: nets}, reg: &fakeRegistrar{}}
	e.sc = &Scanner{WiFi: e.wifi, Log: log}
	if scan {
		e.sc.Initial(context.Background(), 1, 0)
	}
	f := flow.New(flow.Deps{WiFi: e.wifi, Clock: timesync.Always{}, Server: e.reg, Store: &state.Store{Dir: t.TempDir()}, Log: log,
		DeviceUUID: "3f2b8c1e-9a4d-4e7b-8c2a-1d5e6f7a8b9c", APSSID: "Kiosk-Setup-AB12", Security: e.sc.Security})
	e.srv = httptest.NewServer(&Server{Flow: f, Scanner: e.sc, DeviceUUID: "3f2b8c1e-9a4d-4e7b-8c2a-1d5e6f7a8b9c", APSSID: "Kiosk-Setup-AB12", Log: log})
	t.Cleanup(e.srv.Close)
	return e
}

var homeNet = nm.Network{SSID: "HomeNet", Signal: 80, Security: nm.SecWPAPSK}

func newServer(t *testing.T) *httptest.Server { return newEnv(t, true, homeNet).srv }

func get(t *testing.T, url string) string {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

func post(t *testing.T, url string, v url.Values) string {
	t.Helper()
	resp, err := http.PostForm(url, v)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

// waitIdle polls the page until commissioning is no longer running.
func waitIdle(t *testing.T, e *env) string {
	t.Helper()
	for range 400 {
		if s := get(t, e.srv.URL+"/"); !strings.Contains(s, "Working:") {
			return s
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("still working")
	return ""
}

func TestLoadingScreenUntilFirstScan(t *testing.T) {
	e := newEnv(t, false, homeNet)
	s := get(t, e.srv.URL+"/")
	if !strings.Contains(s, "Searching for Wi-Fi networks") || strings.Contains(s, "<form") || !strings.Contains(s, `http-equiv="refresh"`) {
		t.Fatalf("want loading screen:\n%s", s)
	}
	e.sc.Initial(context.Background(), 1, 0)
	if s := get(t, e.srv.URL+"/"); strings.Contains(s, "Searching") || !strings.Contains(s, `<option value="HomeNet"`) {
		t.Fatalf("want form after scan:\n%s", s)
	}
}

func TestEmptyScanFallsBackToTypedName(t *testing.T) {
	e := newEnv(t, true)
	s := get(t, e.srv.URL+"/")
	if strings.Contains(s, "<select") || !strings.Contains(s, `name="ssid_other"`) || !strings.Contains(s, "No networks found") {
		t.Fatalf("want text input only:\n%s", s)
	}
}

func TestNetworkSelect(t *testing.T) {
	e := newEnv(t, true, homeNet,
		nm.Network{SSID: "Cafe <Guest>", Signal: 55, Security: nm.SecOpen},
		nm.Network{SSID: "Corp", Signal: 30, Security: nm.SecUnsupported})
	s := get(t, e.srv.URL+"/")
	for _, want := range []string{
		`<option value="" disabled selected>Choose a network</option>`,
		`<option value="HomeNet">HomeNet · 80%</option>`,
		`<option value="Cafe &lt;Guest&gt;">Cafe &lt;Guest&gt; · 55% · open</option>`,
		`<option value="Corp" disabled>Corp · 30% · not supported</option>`,
		`<option value="__other__">Other network…</option>`,
		`name="ssid_other"`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %s", want)
		}
	}
	if t.Failed() {
		t.Log(s)
	}
}

func TestOtherNetworkAndPrefill(t *testing.T) {
	e := newEnv(t, true, homeNet)
	e.reg.err = &register.APIError{Status: 410, Code: "pairing_code_expired"}
	post(t, e.srv.URL+"/submit", url.Values{
		"name": {"Lobby"}, "ssid": {"__other__"}, "ssid_other": {"Hidden Net"}, "password": {"pw-not-echoed-123"},
		"server_url": {"http://k:8080"}, "pairing_code": {"abcd1234"},
	})
	s := waitIdle(t, e)
	if e.wifi.Candidate != nil || !strings.Contains(s, "expired") {
		t.Fatalf("want failure page:\n%s", s)
	}
	// Typed network refilled into the text box with Other selected, saved
	// password offered, expired code cleared, password never echoed.
	for _, want := range []string{`<option value="__other__" selected>`, `value="Hidden Net"`, `value="http://k:8080"`,
		`value="Lobby"`, "Saved. Leave empty to reuse it", `data-saved-ssid="Hidden Net"`} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(s, "pw-not-echoed-123") || strings.Contains(s, `value="ABCD-1234"`) {
		t.Error("password or used code echoed")
	}
	if t.Failed() {
		t.Log(s)
	}
	// Retry with a new code and no password: joins with the saved one.
	e.reg.err = nil
	post(t, e.srv.URL+"/submit", url.Values{
		"name": {"Lobby"}, "ssid": {"__other__"}, "ssid_other": {"Hidden Net"},
		"server_url": {"http://k:8080"}, "pairing_code": {"wxyz-5678"},
	})
	if s := waitIdle(t, e); !strings.Contains(s, "Setup complete") {
		t.Fatalf("retry did not finish:\n%s", s)
	}
	if c := e.wifi.Client; c == nil || c.SSID != "Hidden Net" || c.Password != "pw-not-echoed-123" {
		t.Fatalf("client creds %+v", c)
	}
}

func TestEveryPathServesPortal(t *testing.T) {
	srv := newServer(t)
	for _, p := range []string{"/", "/hotspot-detect.html", "/generate_204", "/connecttest.txt"} {
		resp, err := http.Get(srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || !strings.Contains(string(body), "Kiosk setup") || !strings.Contains(string(body), "HomeNet") {
			t.Errorf("%s: %d\n%s", p, resp.StatusCode, body)
		}
	}
}

func TestValidationErrorReRendersWithoutPassword(t *testing.T) {
	srv := newServer(t)
	resp, err := http.PostForm(srv.URL+"/submit", url.Values{
		"name": {"Lobby"}, "ssid": {"HomeNet"}, "password": {"pw-not-echoed-123"},
		"server_url": {"https://k"}, "pairing_code": {"bad"},
	})
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	s := string(body)
	if !strings.Contains(s, "Pairing code must be") || !strings.Contains(s, `value="Lobby"`) {
		t.Errorf("missing error or refill:\n%s", s)
	}
	if strings.Contains(s, "pw-not-echoed-123") {
		t.Error("password echoed back")
	}
}
