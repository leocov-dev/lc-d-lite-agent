// Package web serves the captive portal. Every GET path returns the portal
// page, which is what makes phones open the captive sheet (Spike 5).
package web

import (
	"bufio"
	"context"
	"embed"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"lcdcr/edge/portal/internal/flow"
	"lcdcr/edge/portal/internal/nm"
)

//go:embed templates/page.html
var templates embed.FS

var page = template.Must(template.ParseFS(templates, "templates/page.html"))

// Scanner caches Wi-Fi scan results.
type Scanner struct {
	WiFi nm.WiFi
	Log  *slog.Logger

	mu    sync.Mutex
	nets  []nm.Network
	at    time.Time
	ready bool // first scan finished (even if it found nothing)
}

func (s *Scanner) Rescan(ctx context.Context) {
	nets, err := s.WiFi.Scan(ctx)
	if err != nil {
		s.Log.Warn("wifi scan", "error", err)
		return
	}
	s.mu.Lock()
	s.nets, s.at = nets, time.Now()
	s.mu.Unlock()
}

// Initial runs the first scan at startup, retrying a few times while it
// comes back empty (the radio may still be settling into AP mode), then
// marks the scanner ready so the portal leaves its loading screen.
func (s *Scanner) Initial(ctx context.Context, tries int, gap time.Duration) {
	defer func() {
		s.mu.Lock()
		s.ready = true
		s.mu.Unlock()
	}()
	for i := 0; i < tries; i++ {
		s.Rescan(ctx)
		if len(s.Networks()) > 0 {
			return
		}
		select {
		case <-time.After(gap):
		case <-ctx.Done():
			return
		}
	}
}

// Ready reports whether the first scan has finished.
func (s *Scanner) Ready() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ready
}

func (s *Scanner) Networks() []nm.Network {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]nm.Network(nil), s.nets...)
}

// Security implements flow.Deps.Security.
func (s *Scanner) Security(ssid string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, n := range s.nets {
		if n.SSID == ssid {
			return n.Security, true
		}
	}
	return "", false
}

type Server struct {
	Flow    *flow.Flow
	Scanner *Scanner
	APSSID  string
	Zones   []string // timezone choices (see Zones)
	Log     *slog.Logger
}

// Zones lists the IANA zones in dir/zone1970.tab, sorted, UTC first.
func Zones(dir string) []string {
	zones := []string{"UTC"}
	f, err := os.Open(filepath.Join(dir, "zone1970.tab"))
	if err != nil {
		return zones
	}
	defer f.Close()
	var list []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "#") {
			continue
		}
		if fld := strings.Split(line, "\t"); len(fld) >= 3 {
			list = append(list, fld[2])
		}
	}
	sort.Strings(list)
	return append(zones, list...)
}

type pageData struct {
	APSSID     string
	Zones      []string
	Status     flow.Status
	Working    bool
	Failed     bool
	Done       bool
	FormError  string
	Networks   []nm.Network
	Form       flow.Form // Password is never echoed back
	Scanning   bool      // first scan not finished: show the loading screen
	SSIDListed bool      // Form.SSID is one of Networks
	SavedPW    bool      // empty password reuses the verified one for Form.SSID
}

// otherSSID is the select value for "type a network name".
const otherSSID = "__other__"

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/submit":
		s.submit(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/rescan":
		if s.Flow.Status().Phase != flow.Working {
			s.Scanner.Rescan(r.Context())
		}
		http.Redirect(w, r, "/", http.StatusSeeOther)
	case r.Method == http.MethodGet || r.Method == http.MethodHead:
		form := s.Flow.Prefill()
		s.render(w, form, "")
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) submit(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	// The network select sends "ssid"; "Other" (or no scan results) means
	// the typed name in "ssid_other".
	ssid := r.PostFormValue("ssid")
	if ssid == "" || ssid == otherSSID {
		ssid = r.PostFormValue("ssid_other")
	}
	in := flow.Form{
		SSID:          ssid,
		Password:      r.PostFormValue("password"),
		Timezone:      r.PostFormValue("timezone"),
		AdminPassword: r.PostFormValue("admin_password"),
		AdminConfirm:  r.PostFormValue("admin_confirm"),
		SSHKeys:       r.PostFormValue("ssh_keys"),
	}
	err := s.Flow.Submit(in)
	var ve *flow.ValidationError
	switch {
	case err == nil:
		http.Redirect(w, r, "/", http.StatusSeeOther)
	case errors.As(err, &ve):
		in.Password, in.AdminPassword, in.AdminConfirm = "", "", ""
		s.render(w, in, ve.Msg)
	case errors.Is(err, flow.ErrBusy):
		http.Redirect(w, r, "/", http.StatusSeeOther)
	default:
		s.Log.Error("submit", "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

func (s *Server) render(w http.ResponseWriter, form flow.Form, formErr string) {
	st := s.Flow.Status()
	nets := s.Scanner.Networks()
	d := pageData{
		APSSID: s.APSSID, Zones: s.Zones, Status: st,
		Working: st.Phase == flow.Working, Failed: st.Phase == flow.Failed, Done: st.Phase == flow.Done,
		FormError: formErr, Networks: nets, Form: form,
		Scanning: st.Phase == flow.Idle && formErr == "" && !s.Scanner.Ready(),
		SavedPW:  form.SSID != "" && s.Flow.SavedPassword(form.SSID),
	}
	for _, n := range nets {
		if n.SSID == form.SSID {
			d.SSIDListed = true
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := page.Execute(w, d); err != nil {
		s.Log.Error("render", "error", err)
	}
}
