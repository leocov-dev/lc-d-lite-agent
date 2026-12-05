package flow

import (
	"bytes"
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
	"lcdcr/edge/portal/internal/passwd"
	"lcdcr/edge/portal/internal/state"
)

const (
	password = "wifi-secret-77"
	adminPW  = "admin-secret-99"
)

type harness struct {
	f        *Flow
	wifi     *nm.Fake
	store    *state.Store
	logs     *bytes.Buffer
	appliedT []string
	appliedP int
}

func newHarness(t *testing.T) *harness {
	h := &harness{wifi: &nm.Fake{Networks: []nm.Network{{SSID: "Home", Signal: 80, Security: nm.SecWPAPSK}}},
		store: &state.Store{Dir: t.TempDir()}, logs: &bytes.Buffer{}}
	sec := func(ssid string) (string, bool) {
		for _, n := range h.wifi.Networks {
			if n.SSID == ssid {
				return n.Security, true
			}
		}
		return "", false
	}
	h.f = New(Deps{WiFi: h.wifi, Store: h.store,
		Log:      slog.New(slog.NewTextHandler(h.logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		APSSID:   "d-lite-setup-AB12",
		Security: sec,
		ValidTimezone: func(tz string) bool {
			_, err := time.LoadLocation(tz)
			return err == nil
		},
		ApplyTimezone:      func(tz string) error { h.appliedT = append(h.appliedT, tz); return nil },
		ApplyAdminPassword: func() error { h.appliedP++; return nil },
	})
	return h
}

func form() Form {
	return Form{SSID: "Home", Password: password, Timezone: "America/New_York", AdminPassword: adminPW, AdminConfirm: adminPW}
}

func (h *harness) wait(t *testing.T) Status {
	t.Helper()
	for range 400 {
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
	for _, s := range []string{password, adminPW} {
		if strings.Contains(h.logs.String(), s) {
			t.Errorf("secret %q in logs:\n%s", s, h.logs)
		}
	}
}

func TestSuccess(t *testing.T) {
	h := newHarness(t)
	in := form()
	if err := h.f.Submit(in); err != nil {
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
	if !h.store.Complete() {
		t.Error("not marked complete")
	}
	if _, err := os.Stat(filepath.Join(h.store.Dir, "ssh")); !os.IsNotExist(err) {
		t.Error("ssh dir created without keys")
	}
	var set map[string]any
	b, _ := os.ReadFile(filepath.Join(h.store.Dir, "d-lite/settings.json"))
	if json.Unmarshal(b, &set) != nil || set["timezone"] != "America/New_York" {
		t.Errorf("settings %s", b)
	}
	hash, _ := os.ReadFile(filepath.Join(h.store.Dir, "admin/password-hash"))
	if !passwd.Check(adminPW, strings.TrimSpace(string(hash))) {
		t.Errorf("admin hash %q", hash)
	}
	if !slices.Equal(h.appliedT, []string{"America/New_York"}) || h.appliedP != 1 {
		t.Errorf("applied tz %v pw %d", h.appliedT, h.appliedP)
	}
	if h.wifi.Client == nil || h.wifi.Client.Password != password {
		t.Error("wifi not promoted")
	}
	if err := h.f.Submit(form()); !errors.Is(err, ErrBusy) {
		t.Errorf("resubmit after done: %v", err)
	}
	h.assertNoSecretsLogged(t)
}

func TestOptionalFieldsEmpty(t *testing.T) {
	h := newHarness(t)
	if err := h.f.Submit(Form{SSID: "Home", Password: password, AdminPassword: adminPW, AdminConfirm: adminPW}); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.Phase != Done {
		t.Fatalf("status %+v", st)
	}
	for _, f := range []string{"d-lite/settings.json", "ssh/authorized_keys"} {
		if _, err := os.Stat(filepath.Join(h.store.Dir, f)); !os.IsNotExist(err) {
			t.Errorf("%s written without input", f)
		}
	}
	if len(h.appliedT) != 0 {
		t.Error("timezone applied without input")
	}
}

func TestSSHKeysSaved(t *testing.T) {
	h := newHarness(t)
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

func TestFailuresRollBack(t *testing.T) {
	cases := []struct {
		name string
		err  error
		msg  string
	}{
		{"wifi not found", fmt.Errorf("%w: nmcli", nm.ErrNetworkNotFound), "was not found"},
		{"wrong password", fmt.Errorf("%w: nmcli", nm.ErrAuthFailed), "wrong password"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			h.wifi.ConnectErr = c.err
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
				t.Error("promoted or completed after failure")
			}
			if _, err := os.Stat(filepath.Join(h.store.Dir, "d-lite/settings.json")); !os.IsNotExist(err) {
				t.Error("settings written before Wi-Fi joined")
			}
			h.assertNoSecretsLogged(t)
		})
	}
}

func TestValidation(t *testing.T) {
	h := newHarness(t)
	cases := []struct {
		f   Form
		msg string
	}{
		{Form{SSID: "Home", Password: password, Timezone: "Mars/Base"}, "Unknown timezone"},
		{Form{SSID: "Home", Password: password}, "Set an admin password"},
		{Form{SSID: "Home", Password: password, AdminPassword: "short", AdminConfirm: "short"}, "at least 8"},
		{Form{SSID: "Home", Password: password, AdminPassword: adminPW, AdminConfirm: "other-password"}, "do not match"},
		{Form{SSID: "Home", Password: password, SSHKeys: "not a key"}, ""},
		{Form{SSID: "", Password: password}, ""},
	}
	for _, c := range cases {
		err := h.f.Submit(c.f)
		var ve *ValidationError
		if !errors.As(err, &ve) || !strings.Contains(ve.Msg, c.msg) {
			t.Errorf("%+v: got %v, want validation error containing %q", c.f, err, c.msg)
		}
	}
	if len(h.wifi.CallLog()) != 0 {
		t.Error("network touched on validation error")
	}
}

func TestWiFiReusedAfterFailure(t *testing.T) {
	h := newHarness(t)
	// Joined, then saving failed: make the settings dir unwritable.
	os.WriteFile(filepath.Join(h.store.Dir, "d-lite"), []byte("not a dir"), 0o644)
	if err := h.f.Submit(form()); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.Phase != Failed {
		t.Fatalf("status %+v", st)
	}
	pre, saved := h.f.Prefill(), h.f.SavedPassword("Home")
	if !saved || pre.SSID != "Home" || pre.Password != "" || pre.Timezone != "America/New_York" {
		t.Fatalf("prefill %+v saved=%v", pre, saved)
	}
	os.Remove(filepath.Join(h.store.Dir, "d-lite"))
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

func TestWrongPasswordNotSaved(t *testing.T) {
	h := newHarness(t)
	h.wifi.ConnectErr = fmt.Errorf("%w: nmcli", nm.ErrAuthFailed)
	h.f.Submit(form())
	h.wait(t)
	if h.f.SavedPassword("Home") {
		t.Error("password that failed to join was kept")
	}
}
