package web

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lcdcr/edge/portal/internal/flow"
	"lcdcr/edge/portal/internal/nm"
	"lcdcr/edge/portal/internal/state"
)

type env struct {
	srv  *httptest.Server
	wifi *nm.Fake
	sc   *Scanner
	dir  string
}

func newEnv(t *testing.T, scan bool, nets ...nm.Network) *env {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	e := &env{wifi: &nm.Fake{Networks: nets}, dir: t.TempDir()}
	e.sc = &Scanner{WiFi: e.wifi, Log: log}
	if scan {
		e.sc.Initial(context.Background(), 1, 0)
	}
	f := flow.New(flow.Deps{WiFi: e.wifi, Store: &state.Store{Dir: e.dir}, Log: log,
		APSSID: "d-lite-setup-AB12", Security: e.sc.Security,
		ValidTimezone: func(tz string) bool { _, err := time.LoadLocation(tz); return err == nil }})
	e.srv = httptest.NewServer(&Server{Flow: f, Scanner: e.sc, APSSID: "d-lite-setup-AB12",
		Zones: []string{"UTC", "America/New_York", "Europe/Berlin"}, Log: log})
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
	if strings.Contains(s, `<select id="ssid"`) || !strings.Contains(s, `name="ssid_other"`) || !strings.Contains(s, "No networks found") {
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
	// Joining works, saving fails (settings path blocked): Wi-Fi is kept.
	os.WriteFile(filepath.Join(e.dir, "d-lite"), []byte("x"), 0o644)
	post(t, e.srv.URL+"/submit", url.Values{
		"ssid": {"__other__"}, "ssid_other": {"Hidden Net"}, "password": {"pw-not-echoed-123"},
		"timezone": {"Europe/Berlin"}, "admin_password": {"admin-not-echoed-1"}, "admin_confirm": {"admin-not-echoed-1"},
	})
	s := waitIdle(t, e)
	if !strings.Contains(s, "saving the timezone failed") {
		t.Fatalf("want failure page:\n%s", s)
	}
	for _, want := range []string{`<option value="__other__" selected>`, `value="Hidden Net"`,
		`<option selected>Europe/Berlin</option>`, "Saved. Leave empty to reuse it", `data-saved-ssid="Hidden Net"`} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(s, "pw-not-echoed-123") || strings.Contains(s, "admin-not-echoed-1") {
		t.Error("password echoed")
	}
	if t.Failed() {
		t.Log(s)
	}
	os.Remove(filepath.Join(e.dir, "d-lite"))
	post(t, e.srv.URL+"/submit", url.Values{"ssid": {"__other__"}, "ssid_other": {"Hidden Net"}, "timezone": {"Europe/Berlin"},
		"admin_password": {"admin-not-echoed-1"}, "admin_confirm": {"admin-not-echoed-1"}})
	if s := waitIdle(t, e); !strings.Contains(s, "Setup complete") || !strings.Contains(s, "Look at the display") {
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
		if resp.StatusCode != 200 || !strings.Contains(string(body), "D-Lite setup") || !strings.Contains(string(body), "HomeNet") {
			t.Errorf("%s: %d\n%s", p, resp.StatusCode, body)
		}
	}
}

func TestValidationErrorReRendersWithoutPassword(t *testing.T) {
	srv := newServer(t)
	resp, err := http.PostForm(srv.URL+"/submit", url.Values{
		"ssid": {"HomeNet"}, "password": {"pw-not-echoed-123"}, "timezone": {"America/New_York"},
		"admin_password": {"admin-pw-123"}, "admin_confirm": {"different-123"},
	})
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	s := string(body)
	if !strings.Contains(s, "do not match") || !strings.Contains(s, `<option selected>America/New_York</option>`) {
		t.Errorf("missing error or refill:\n%s", s)
	}
	for _, secret := range []string{"pw-not-echoed-123", "admin-pw-123", "different-123"} {
		if strings.Contains(s, secret) {
			t.Errorf("%s echoed back", secret)
		}
	}
}
