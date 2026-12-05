package status

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"lcdcr/edge/agent/internal/linker"
)

type fixed linker.State

func noSetup() (bool, string) { return false, "" }

func (f fixed) State() (linker.State, <-chan struct{}) { return linker.State(f), nil }

func get(t *testing.T, s linker.State, path string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	Handler(fixed(s), func(context.Context) bool { return true }, noSetup).ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	if rec.Code != 200 {
		t.Fatalf("%s: %d", path, rec.Code)
	}
	b, _ := io.ReadAll(rec.Body)
	return string(b)
}

func TestLinkingPageShowsCode(t *testing.T) {
	body := get(t, linker.State{Phase: linker.PhaseLinking, Code: "ZCKGBX"}, "/")
	if !strings.Contains(body, `<div class="code">ZCKGBX</div>`) || !strings.Contains(body, "Displays &amp; Devices") {
		t.Fatal(body)
	}
}

func TestLinkedPageDoesNotExposeURL(t *testing.T) {
	body := get(t, linker.State{Phase: linker.PhaseLinked, DisplayURL: "https://dakboard.com/display/uuid/a"}, "/")
	if !strings.Contains(body, "Loading your DAKboard screen") || strings.Contains(body, "https://dakboard.com/display/uuid/a") {
		t.Fatal(body)
	}
}

func TestStateJSON(t *testing.T) {
	var s linker.State
	if err := json.Unmarshal([]byte(get(t, linker.State{Phase: linker.PhaseLinking, Code: "X"}, "/state.json")), &s); err != nil || s.Code != "X" {
		t.Fatalf("%+v %v", s, err)
	}
}

func TestOnlineJSON(t *testing.T) {
	for _, want := range []bool{true, false} {
		rec := httptest.NewRecorder()
		Handler(fixed(linker.State{}), func(context.Context) bool { return want }, noSetup).ServeHTTP(rec, httptest.NewRequest("GET", "/online.json", nil))
		var o map[string]bool
		if err := json.Unmarshal(rec.Body.Bytes(), &o); err != nil || o["online"] != want {
			t.Fatalf("want %v: %s", want, rec.Body.String())
		}
	}
}

func TestLinkedPageWaitsForNetwork(t *testing.T) {
	body := get(t, linker.State{Phase: linker.PhaseLinked, DisplayURL: "https://dakboard.com/display/uuid/a"}, "/")
	if !strings.Contains(body, "No internet connection. Retrying") || !strings.Contains(body, "/online.json") {
		t.Fatal(body)
	}
}

func TestSetupPendingShowsSSID(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler(fixed(linker.State{Phase: linker.PhaseStarting}), func(context.Context) bool { return true },
		func() (bool, string) { return true, "d-lite-setup-AB12" }).ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if !strings.Contains(rec.Body.String(), "<strong>d-lite-setup-AB12</strong>") {
		t.Fatal(rec.Body.String())
	}
}
