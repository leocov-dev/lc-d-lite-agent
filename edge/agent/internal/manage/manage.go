// Package manage is the on-device management portal at http://<device IP>/
// (DAKboard's "View Device Settings" links there). LAN only, plain HTTP,
// protected by the admin password ($6$ hash in <data>/admin/password-hash).
// With no password set yet, the first visitor sets one.
//
// It never shows link codes, DAKboard serial/id or the display URL.
package manage

import (
	"bufio"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"errors"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"lcdcr/edge/agent/internal/atomicfile"
	"lcdcr/edge/agent/internal/display"
	"lcdcr/edge/agent/internal/linker"
	"lcdcr/edge/agent/internal/passwd"
	"lcdcr/edge/agent/internal/settings"
	"lcdcr/edge/agent/internal/sshkeys"
	"lcdcr/edge/agent/internal/update"
)

//go:embed page.html
var pageHTML string

var page = template.Must(template.New("page").Funcs(template.FuncMap{
	"has": slices.Contains[[]int, int],
}).Parse(pageHTML))

const (
	sessionCookie = "d-lite-session"
	sessionTTL    = 12 * time.Hour
	minPassword   = 8
)

// LinkControl is linker.Linker.
type LinkControl interface {
	State() (linker.State, <-chan struct{})
	Relink()
}

// Portal serves the management UI. Set the fields, then use Handler.
type Portal struct {
	DataDir     string
	Settings    *settings.Store
	Link        LinkControl
	Modes       func() []string
	Meminfo     func() (totalMB, availMB int, ok bool)
	IPs         func() []string
	Version     string
	ZoneinfoDir string // /usr/share/zoneinfo
	// Actions; errors are shown to the user.
	Reboot        func() error
	ApplyPassword func() error // apply the hash file to the admin login
	ApplyTimezone func(tz string) error
	// SetSSH starts (true) or stops the SSH server now; nil does nothing.
	SetSSH func(on bool) error
	// LastUpdate is the weekly system update's last result; nil hides it.
	LastUpdate func() (update.Result, bool)
	Log        *slog.Logger

	setupMu  sync.Mutex // serializes setting the first password
	mu       sync.Mutex
	sessions map[string]session
	failures []time.Time // recent failed logins (rate limit)
	zones    []string
}

type session struct {
	csrf    string
	expires time.Time
}

func (p *Portal) hashPath() string { return filepath.Join(p.DataDir, "admin", "password-hash") }

// sshKeysPath is read by sshd for the admin login (AuthorizedKeysFile); the
// setup portal writes the same file.
func (p *Portal) sshKeysPath() string { return filepath.Join(p.DataDir, "ssh", "authorized_keys") }

// sshDisabledPath, when present, keeps sshd from starting (a drop-in on
// ssh.service in the image: ConditionPathExists=!/data/ssh/disabled).
func (p *Portal) sshDisabledPath() string { return filepath.Join(p.DataDir, "ssh", "disabled") }

func (p *Portal) sshOn() bool {
	_, err := os.Stat(p.sshDisabledPath())
	return err != nil
}

func (p *Portal) sshKeys() string {
	b, err := os.ReadFile(p.sshKeysPath())
	if err != nil {
		return ""
	}
	return string(b)
}

func (p *Portal) passwordHash() string {
	b, err := os.ReadFile(p.hashPath())
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.SplitN(string(b), "\n", 2)[0])
}

// Handler returns the portal's HTTP handler.
func (p *Portal) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", p.index)
	mux.HandleFunc("POST /login", p.login)
	mux.HandleFunc("POST /logout", p.withSession(p.logout))
	mux.HandleFunc("POST /setup-password", p.setupPassword)
	mux.HandleFunc("POST /settings", p.withSession(p.saveSettings))
	mux.HandleFunc("POST /password", p.withSession(p.changePassword))
	mux.HandleFunc("POST /ssh-keys", p.withSession(p.saveSSHKeys))
	mux.HandleFunc("POST /relink", p.withSession(p.relink))
	mux.HandleFunc("POST /reboot", p.withSession(p.reboot))
	return lanOnly(securityHeaders(mux))
}

func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'")
		h.ServeHTTP(w, r)
	})
}

// lanOnly rejects clients that are not on a private, link-local or loopback
// address.
func lanOnly(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		a, perr := netip.ParseAddr(host)
		if err != nil || perr != nil {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		a = a.Unmap()
		if !(a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast()) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (p *Portal) newSession(w http.ResponseWriter) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sessions == nil {
		p.sessions = map[string]session{}
	}
	now := time.Now()
	for k, s := range p.sessions {
		if now.After(s.expires) {
			delete(p.sessions, k)
		}
	}
	id := randHex(32)
	p.sessions[id] = session{csrf: randHex(16), expires: now.Add(sessionTTL)}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: id, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, MaxAge: int(sessionTTL.Seconds())})
}

func (p *Portal) session(r *http.Request) (string, session, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return "", session{}, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.sessions[c.Value]
	if !ok || time.Now().After(s.expires) {
		return "", session{}, false
	}
	return c.Value, s, true
}

// withSession requires a valid session and CSRF token.
func (p *Portal) withSession(h func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, s, ok := p.session(r)
		if !ok || p.passwordHash() == "" {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		if subtle.ConstantTimeCompare([]byte(r.PostFormValue("csrf")), []byte(s.csrf)) != 1 {
			http.Error(w, "stale form; reload the page", http.StatusForbidden)
			return
		}
		h(w, r, id)
	}
}

func (p *Portal) rateLimited() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	cut := time.Now().Add(-time.Minute)
	p.failures = slices.DeleteFunc(p.failures, func(t time.Time) bool { return t.Before(cut) })
	return len(p.failures) >= 10
}

func (p *Portal) failed() {
	p.mu.Lock()
	p.failures = append(p.failures, time.Now())
	p.mu.Unlock()
	time.Sleep(time.Second)
}

type scheduleRow struct {
	Index           int
	OnTime, OffTime string
	Days            []int
}

type modeOption struct {
	Name, Warning string
	Selected      bool
}

type view struct {
	Msg, Err     string
	NeedSetup    bool
	NeedLogin    bool
	CSRF         string
	Version      string
	LinkStatus   string
	LastCheckIn  string
	IPs          []string
	MemTotal     int
	MemAvail     int
	ScreenOn     bool
	ScreenUntil  string // when the schedule next changes it, "" if never
	Settings     settings.Settings
	AutoMode     bool
	Modes        []modeOption
	Zones        []string
	Schedules    []scheduleRow
	Weekdays     []string
	Orients      []int
	SSHKeys      string
	SSHOn        bool
	MaxSchedules int
	UpdateDay    int
	UpdateTime   string
	LastUpdate   string
}

func (p *Portal) render(w http.ResponseWriter, r *http.Request, v view) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if v.Msg == "" {
		v.Msg = r.URL.Query().Get("msg")
	}
	if err := page.Execute(w, v); err != nil {
		p.Log.Error("render management page", "error", err)
	}
}

func (p *Portal) index(w http.ResponseWriter, r *http.Request) {
	if p.passwordHash() == "" {
		p.render(w, r, view{NeedSetup: true})
		return
	}
	_, s, ok := p.session(r)
	if !ok {
		p.render(w, r, view{NeedLogin: true})
		return
	}
	p.render(w, r, p.dashboard(s.csrf))
}

func (p *Portal) dashboard(csrf string) view {
	st, _, err := p.Settings.Get()
	v := view{CSRF: csrf, Version: p.Version, IPs: p.IPs(), Settings: st, AutoMode: st.VideoMode == "",
		Weekdays: []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}, Orients: []int{0, 90, 180, 270},
		SSHKeys: p.sshKeys(), SSHOn: p.sshOn(), MaxSchedules: settings.MaxSchedules}
	if err != nil {
		v.Err = "Saved settings were unreadable; showing defaults. Saving fixes the file."
	}
	ls, _ := p.Link.State()
	switch ls.Phase {
	case linker.PhaseLinked:
		v.LinkStatus = "Linked to DAKboard"
		if !ls.LastCheckIn.IsZero() {
			v.LastCheckIn = ls.LastCheckIn.Local().Format("2006-01-02 15:04")
		}
		if ls.LastError != "" {
			v.LinkStatus += " (last check-in failed; retrying)"
		}
	case linker.PhaseLinking:
		v.LinkStatus = "Not linked: the display shows a link code to enter at dakboard.com"
	default:
		v.LinkStatus = "Starting"
	}
	tot, av, ok := p.Meminfo()
	if ok {
		v.MemTotal, v.MemAvail = tot, av
	}
	loc := time.Local
	if st.Timezone != "" {
		if l, err := time.LoadLocation(st.Timezone); err == nil {
			loc = l
		}
	}
	now := time.Now().In(loc)
	v.ScreenOn = display.ScreenOn(now, st.Schedules)
	if c, ok := display.NextChange(now, st.Schedules); ok {
		v.ScreenUntil = c.Format("15:04")
		if c.YearDay() != now.YearDay() {
			v.ScreenUntil = c.Format("Mon 15:04")
		}
	}
	modes := p.Modes()
	if st.VideoMode != "" && !slices.Contains(modes, st.VideoMode) {
		modes = append(modes, st.VideoMode) // keep the saved choice visible
	}
	for _, m := range modes {
		v.Modes = append(v.Modes, modeOption{Name: m, Selected: m == st.VideoMode, Warning: display.MemoryWarning(m, tot)})
	}
	day, hm := st.UpdateAt()
	v.UpdateDay, v.UpdateTime = int(day), hm
	if p.LastUpdate != nil {
		if r, ok := p.LastUpdate(); ok {
			v.LastUpdate = r.Time.In(loc).Format("Mon 2006-01-02 15:04") + ": "
			switch r.Result {
			case "ok":
				v.LastUpdate += strconv.Itoa(r.Upgraded) + " packages updated"
			case "no network":
				v.LastUpdate += "skipped, no network"
			default:
				v.LastUpdate += "failed (tried again next week)"
			}
		}
	}
	v.Zones = p.zoneList()
	for i, s := range st.Schedules {
		v.Schedules = append(v.Schedules, scheduleRow{Index: i, OnTime: s.OnTime, OffTime: s.OffTime, Days: s.Days})
	}
	return v
}

// zoneList reads zone1970.tab once; UTC first.
func (p *Portal) zoneList() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.zones != nil {
		return p.zones
	}
	zones := []string{"UTC"}
	f, err := os.Open(filepath.Join(p.ZoneinfoDir, "zone1970.tab"))
	if err == nil {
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
		zones = append(zones, list...)
	}
	p.zones = zones
	return zones
}

func (p *Portal) login(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	hash := p.passwordHash()
	if hash == "" {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	if p.rateLimited() {
		p.render(w, r, view{NeedLogin: true, Err: "Too many attempts. Wait a minute."})
		return
	}
	if !passwd.Check(r.PostFormValue("password"), hash) {
		p.failed()
		p.Log.Warn("management portal: failed login")
		p.render(w, r, view{NeedLogin: true, Err: "Wrong password."})
		return
	}
	p.newSession(w)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (p *Portal) logout(w http.ResponseWriter, r *http.Request, id string) {
	p.mu.Lock()
	delete(p.sessions, id)
	p.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (p *Portal) writeHash(pw string) error {
	h, err := passwd.Hash(pw)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p.hashPath()), 0o700); err != nil {
		return err
	}
	if err := atomicfile.WriteFile(p.hashPath(), []byte(h+"\n"), 0o600); err != nil {
		return err
	}
	if p.ApplyPassword != nil {
		if err := p.ApplyPassword(); err != nil {
			p.Log.Warn("apply admin password to the login account", "error", err)
		}
	}
	return nil
}

func checkNew(pw, confirm string) error {
	if len(pw) < minPassword {
		return errors.New("Use at least 8 characters.")
	}
	if pw != confirm {
		return errors.New("The passwords do not match.")
	}
	return nil
}

// setupPassword sets the first password (only while none is set).
func (p *Portal) setupPassword(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	p.setupMu.Lock()
	defer p.setupMu.Unlock()
	if p.passwordHash() != "" {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	pw, confirm := r.PostFormValue("password"), r.PostFormValue("confirm")
	if err := checkNew(pw, confirm); err != nil {
		p.render(w, r, view{NeedSetup: true, Err: err.Error()})
		return
	}
	if err := p.writeHash(pw); err != nil {
		p.Log.Error("save admin password", "error", err)
		p.render(w, r, view{NeedSetup: true, Err: "Could not save the password."})
		return
	}
	p.Log.Info("management portal: admin password set")
	p.newSession(w)
	http.Redirect(w, r, "/?msg=Password+set.", http.StatusSeeOther)
}

func (p *Portal) changePassword(w http.ResponseWriter, r *http.Request, id string) {
	if !passwd.Check(r.PostFormValue("current"), p.passwordHash()) {
		p.failed()
		v := p.dashboard(p.csrfOf(id))
		v.Err = "Current password is wrong."
		p.render(w, r, v)
		return
	}
	if err := checkNew(r.PostFormValue("password"), r.PostFormValue("confirm")); err != nil {
		v := p.dashboard(p.csrfOf(id))
		v.Err = err.Error()
		p.render(w, r, v)
		return
	}
	if err := p.writeHash(r.PostFormValue("password")); err != nil {
		p.Log.Error("save admin password", "error", err)
		v := p.dashboard(p.csrfOf(id))
		v.Err = "Could not save the password."
		p.render(w, r, v)
		return
	}
	p.Log.Info("management portal: admin password changed")
	http.Redirect(w, r, "/?msg=Password+changed.", http.StatusSeeOther)
}

// saveSSHKeys replaces the admin login's SSH keys. They grant shell access,
// so it asks for the admin password again, as changing the password does.
// Empty removes every key (no SSH login).
func (p *Portal) saveSSHKeys(w http.ResponseWriter, r *http.Request, id string) {
	text := r.PostFormValue("ssh_keys")
	on := r.PostFormValue("ssh_on") != ""
	fail := func(msg string) {
		v := p.dashboard(p.csrfOf(id))
		v.SSHKeys, v.SSHOn = text, on
		v.Err = msg
		p.render(w, r, v)
	}
	if !passwd.Check(r.PostFormValue("current"), p.passwordHash()) {
		p.failed()
		fail("SSH keys not saved: the admin password is wrong.")
		return
	}
	keys, err := sshkeys.Parse(text)
	if err != nil {
		fail("SSH keys not saved: " + err.Error() + ".")
		return
	}
	if err := p.writeSSHKeys(keys); err != nil {
		p.Log.Error("save SSH keys", "error", err)
		fail("Could not save the SSH keys.")
		return
	}
	if err := p.writeSSHOn(on); err != nil {
		p.Log.Error("save SSH on/off", "error", err)
		fail("Could not turn SSH on or off.")
		return
	}
	p.Log.Info("management portal: SSH saved", "keys", len(keys), "on", on)
	msg := "SSH saved: off."
	if on && len(keys) > 0 {
		msg = "SSH saved: on."
	} else if on {
		msg = "SSH saved: on, but no keys, so nobody can log in."
	}
	http.Redirect(w, r, "/?msg="+template.URLQueryEscaper(msg), http.StatusSeeOther)
}

// writeSSHOn records the choice (survives reboots) and applies it now.
func (p *Portal) writeSSHOn(on bool) error {
	if on {
		if err := os.Remove(p.sshDisabledPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	} else {
		if err := os.MkdirAll(filepath.Dir(p.sshDisabledPath()), 0o755); err != nil {
			return err
		}
		if err := atomicfile.WriteFile(p.sshDisabledPath(), nil, 0o644); err != nil {
			return err
		}
	}
	if p.SetSSH != nil {
		if err := p.SetSSH(on); err != nil {
			p.Log.Warn("start or stop the SSH server", "on", on, "error", err)
		}
	}
	return nil
}

// writeSSHKeys writes the keys root-owned and world-readable (sshd's
// StrictModes; they are public keys), or removes the file when empty.
func (p *Portal) writeSSHKeys(keys []string) error {
	if len(keys) == 0 {
		if err := os.Remove(p.sshKeysPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p.sshKeysPath()), 0o755); err != nil {
		return err
	}
	return atomicfile.WriteFile(p.sshKeysPath(), []byte(strings.Join(keys, "\n")+"\n"), 0o644)
}

func (p *Portal) csrfOf(id string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sessions[id].csrf
}

func (p *Portal) saveSettings(w http.ResponseWriter, r *http.Request, id string) {
	old, _, _ := p.Settings.Get()
	ns := old
	var err error
	if ns.Orientation, err = strconv.Atoi(r.PostFormValue("orientation")); err != nil {
		ns.Orientation = -1
	}
	ns.VideoMode = r.PostFormValue("video_mode")
	ns.UpdatesOff = r.PostFormValue("updates_on") == ""
	if d := r.PostFormValue("update_day"); d != "" {
		if ns.UpdateDay, err = strconv.Atoi(d); err != nil {
			ns.UpdateDay = -1
		}
	}
	if t := strings.TrimSpace(r.PostFormValue("update_time")); t != "" {
		ns.UpdateTime = t
	}
	if ns.UpdateTime == settings.DefaultUpdateTime {
		ns.UpdateTime = ""
	}
	ns.Timezone = r.PostFormValue("timezone")
	ns.Schedules = nil
	for i := 0; i < settings.MaxSchedules; i++ {
		k := strconv.Itoa(i)
		on, off := strings.TrimSpace(r.PostFormValue("on_"+k)), strings.TrimSpace(r.PostFormValue("off_"+k))
		if on == "" && off == "" {
			continue
		}
		if len(r.PostForm["days_"+k]) == 0 {
			v := p.dashboard(p.csrfOf(id))
			v.Err = "Not saved: tick at least one day for each row of on hours."
			p.render(w, r, v)
			return
		}
		var days []int
		for _, d := range r.PostForm["days_"+k] {
			if n, err := strconv.Atoi(d); err == nil {
				days = append(days, n)
			}
		}
		if len(days) == 7 {
			days = nil
		}
		ns.Schedules = append(ns.Schedules, settings.Schedule{Days: days, OnTime: on, OffTime: off})
	}
	if err := p.Settings.Save(ns); err != nil {
		v := p.dashboard(p.csrfOf(id))
		v.Settings = ns
		v.Err = "Not saved: " + err.Error()
		p.render(w, r, v)
		return
	}
	if ns.Timezone != old.Timezone && ns.Timezone != "" && p.ApplyTimezone != nil {
		if err := p.ApplyTimezone(ns.Timezone); err != nil {
			p.Log.Warn("apply timezone", "error", err)
		}
	}
	p.Log.Info("management portal: settings saved", "orientation", ns.Orientation, "video_mode", ns.VideoMode,
		"timezone", ns.Timezone, "schedules", len(ns.Schedules), "updates_off", ns.UpdatesOff)
	msg := "Saved."
	if ns.Orientation != old.Orientation || ns.VideoMode != old.VideoMode || ns.Timezone != old.Timezone {
		msg = "Saved. The display restarts to apply it."
	}
	http.Redirect(w, r, "/?msg="+template.URLQueryEscaper(msg), http.StatusSeeOther)
}

func (p *Portal) relink(w http.ResponseWriter, r *http.Request, _ string) {
	p.Log.Info("management portal: relink requested")
	p.Link.Relink()
	http.Redirect(w, r, "/?msg="+template.URLQueryEscaper("Relinking: the display shows a new link code."), http.StatusSeeOther)
}

func (p *Portal) reboot(w http.ResponseWriter, r *http.Request, _ string) {
	p.Log.Info("management portal: reboot requested")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(`<!DOCTYPE html><meta charset="utf-8"><title>Rebooting</title><p style="font-family:system-ui">Rebooting. This page will be back in about a minute: <a href="/">reload</a>.</p>`))
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	go func() {
		time.Sleep(time.Second)
		if err := p.Reboot(); err != nil {
			p.Log.Error("reboot", "error", err)
		}
	}()
}
