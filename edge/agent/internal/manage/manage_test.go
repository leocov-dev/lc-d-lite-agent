package manage

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"lcdcr/edge/agent/internal/linker"
	"lcdcr/edge/agent/internal/passwd"
	"lcdcr/edge/agent/internal/settings"
)

type fakeLink struct {
	mu      sync.Mutex
	relinks int
}

func (f *fakeLink) State() (linker.State, <-chan struct{}) {
	return linker.State{Phase: linker.PhaseLinked, DisplayURL: "https://dakboard.com/display/uuid/SECRET", Code: "CODE42"}, nil
}
func (f *fakeLink) Relink() { f.mu.Lock(); f.relinks++; f.mu.Unlock() }

type client struct {
	t      *testing.T
	h      http.Handler
	cookie *http.Cookie
	remote string
}

func (c *client) do(method, path string, form url.Values) (*http.Response, string) {
	c.t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	r := httptest.NewRequest(method, path, body)
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	r.RemoteAddr = c.remote
	if c.cookie != nil {
		r.AddCookie(c.cookie)
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, r)
	resp := rec.Result()
	for _, ck := range resp.Cookies() {
		if ck.Name == sessionCookie {
			if ck.MaxAge < 0 {
				c.cookie = nil
			} else {
				c.cookie = ck
			}
		}
	}
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

var csrfRe = regexp.MustCompile(`name="csrf" value="([0-9a-f]+)"`)

func (c *client) csrf() string {
	_, body := c.do("GET", "/", nil)
	m := csrfRe.FindStringSubmatch(body)
	if m == nil {
		c.t.Fatalf("no csrf in page:\n%s", body)
	}
	return m[1]
}

func newPortal(t *testing.T) (*Portal, *fakeLink, *bytes.Buffer) {
	dir := t.TempDir()
	link := &fakeLink{}
	var log bytes.Buffer
	p := &Portal{
		DataDir: dir, Settings: &settings.Store{Dir: dir}, Link: link,
		Modes:   func() []string { return []string{"1920x1080", "3840x2160", "1280x720"} },
		Meminfo: func() (int, int, bool) { return 424, 300, true },
		IPs:     func() []string { return []string{"10.0.1.71"} },
		Version: "0.01", ZoneinfoDir: "/usr/share/zoneinfo",
		Reboot: func() error { return nil }, Log: slog.New(slog.NewTextHandler(&log, nil)),
	}
	return p, link, &log
}

func TestNonLANRejected(t *testing.T) {
	p, _, _ := newPortal(t)
	c := &client{t: t, h: p.Handler(), remote: "8.8.8.8:1234"}
	if resp, _ := c.do("GET", "/", nil); resp.StatusCode != 403 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	for _, ok := range []string{"192.168.1.5:1", "10.0.0.2:1", "[fe80::1]:1", "[fd00::5]:1", "127.0.0.1:1"} {
		c.remote = ok
		if resp, _ := c.do("GET", "/", nil); resp.StatusCode != 200 {
			t.Fatalf("%s: status %d", ok, resp.StatusCode)
		}
	}
}

func TestFirstVisitSetsPasswordThenSettings(t *testing.T) {
	p, link, log := newPortal(t)
	c := &client{t: t, h: p.Handler(), remote: "192.168.1.20:5000"}
	if _, body := c.do("GET", "/", nil); !strings.Contains(body, "Set an admin password") {
		t.Fatal(body)
	}
	if _, body := c.do("POST", "/setup-password", url.Values{"password": {"short"}, "confirm": {"short"}}); !strings.Contains(body, "at least 8") {
		t.Fatal(body)
	}
	c.do("POST", "/setup-password", url.Values{"password": {"hunter2hunter2"}, "confirm": {"hunter2hunter2"}})
	b, err := os.ReadFile(filepath.Join(p.DataDir, "admin", "password-hash"))
	if err != nil || !passwd.Check("hunter2hunter2", strings.TrimSpace(string(b))) {
		t.Fatalf("hash file: %q %v", b, err)
	}
	fi, _ := os.Stat(filepath.Join(p.DataDir, "admin", "password-hash"))
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
	// Second setup attempt is ignored.
	c2 := &client{t: t, h: p.Handler(), remote: "192.168.1.21:5000"}
	c2.do("POST", "/setup-password", url.Values{"password": {"attacker123"}, "confirm": {"attacker123"}})
	b2, _ := os.ReadFile(filepath.Join(p.DataDir, "admin", "password-hash"))
	if string(b2) != string(b) {
		t.Fatal("password replaced without auth")
	}

	_, body := c.do("GET", "/", nil)
	for _, leak := range []string{"SECRET", "CODE42"} {
		if strings.Contains(body, leak) {
			t.Fatalf("page leaks %q", leak)
		}
	}
	if !strings.Contains(body, "Linked to DAKboard") || !strings.Contains(body, "3840x2160 ⚠") {
		t.Fatal(body)
	}

	tok := c.csrf()
	form := url.Values{"csrf": {tok}, "orientation": {"90"}, "video_mode": {"1280x720"}, "timezone": {"America/New_York"},
		"on_0": {"06:30"}, "off_0": {"22:00"}, "days_0": {"1", "2", "3", "4", "5"}, "on_1": {""}, "off_1": {""}}
	if resp, body := c.do("POST", "/settings", form); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("save: %d %s", resp.StatusCode, body)
	}
	st, _, _ := p.Settings.Get()
	if st.Orientation != 90 || st.VideoMode != "1280x720" || st.Timezone != "America/New_York" ||
		len(st.Schedules) != 1 || len(st.Schedules[0].Days) != 5 {
		t.Fatalf("settings %+v", st)
	}

	// Missing CSRF token is refused.
	if resp, _ := c.do("POST", "/relink", url.Values{}); resp.StatusCode != 403 {
		t.Fatalf("relink without csrf: %d", resp.StatusCode)
	}
	c.do("POST", "/relink", url.Values{"csrf": {tok}})
	if link.relinks != 1 {
		t.Fatalf("relinks %d", link.relinks)
	}
	if strings.Contains(log.String(), "hunter2") {
		t.Fatal("log leaks password")
	}
}

func TestLoginRequired(t *testing.T) {
	p, link, _ := newPortal(t)
	h, _ := passwd.Hash("correct-horse")
	os.MkdirAll(filepath.Join(p.DataDir, "admin"), 0o700)
	os.WriteFile(filepath.Join(p.DataDir, "admin", "password-hash"), []byte(h+"\n"), 0o600)
	c := &client{t: t, h: p.Handler(), remote: "10.0.0.9:1"}
	if _, body := c.do("GET", "/", nil); !strings.Contains(body, "Sign in") {
		t.Fatal(body)
	}
	if resp, _ := c.do("POST", "/relink", url.Values{"csrf": {"x"}}); resp.StatusCode != http.StatusSeeOther || link.relinks != 0 {
		t.Fatal("relink without login")
	}
	if _, body := c.do("POST", "/login", url.Values{"password": {"nope"}}); !strings.Contains(body, "Wrong password") {
		t.Fatal(body)
	}
	c.do("POST", "/login", url.Values{"password": {"correct-horse"}})
	if _, body := c.do("GET", "/", nil); !strings.Contains(body, "Save settings") {
		t.Fatal(body)
	}
	// Bad settings are reported, not saved.
	tok := c.csrf()
	if _, body := c.do("POST", "/settings", url.Values{"csrf": {tok}, "orientation": {"45"}}); !strings.Contains(body, "Not saved") {
		t.Fatal(body)
	}
	c.do("POST", "/logout", url.Values{"csrf": {tok}})
	if _, body := c.do("GET", "/", nil); !strings.Contains(body, "Sign in") {
		t.Fatal("still signed in after logout")
	}
}
