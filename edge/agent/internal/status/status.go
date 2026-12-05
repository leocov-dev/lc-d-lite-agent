// Package status serves the on-screen pages the display's browser shows
// before a DAKboard screen is available: setup instructions, the link code
// screen and a waiting / no-connection screen. The display supervisor
// switches the browser to the display URL itself (no in-page navigation).
//
// It exposes the link code and display URL: bind to localhost only.
package status

import (
	"context"
	_ "embed"
	"encoding/json"
	"html/template"
	"net/http"
	"sync"
	"time"

	"lcdcr/edge/agent/internal/linker"
)

//go:embed page.html
var pageHTML string

var page = template.Must(template.New("page").Parse(pageHTML))

// Source gives the current linker state.
type Source interface {
	State() (linker.State, <-chan struct{})
}

// Online reports whether DAKboard is reachable.
type Online func(ctx context.Context) bool

// Setup reports whether Wi-Fi setup is still pending and the setup
// network's name, for the setup instructions screen.
type Setup func() (pending bool, ssid string)

// view is what the page template sees.
type view struct {
	linker.State
	SetupPending bool
	SetupSSID    string
}

// Handler serves / (HTML), /state.json and /online.json. With no internet
// the page says so; the supervisor launches the display URL only once
// DAKboard is reachable, so a boot without internet never shows a browser
// error page.
func Handler(src Source, online Online, setup Setup) http.Handler {
	mux := http.NewServeMux()
	var mu sync.Mutex
	var last time.Time
	var lastOK bool
	mux.HandleFunc("GET /online.json", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if time.Since(last) > 3*time.Second {
			ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
			lastOK, last = online(ctx), time.Now()
			cancel()
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(map[string]bool{"online": lastOK})
	})
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		s, _ := src.State()
		v := view{State: s}
		v.SetupPending, v.SetupSSID = setup()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		page.Execute(w, v)
	})
	mux.HandleFunc("GET /state.json", func(w http.ResponseWriter, r *http.Request) {
		s, _ := src.State()
		pending, _ := setup()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(struct {
			linker.State
			SetupPending bool `json:"setup_pending"`
		}{s, pending})
	})
	return mux
}

// ProbeDAKboard returns an Online that succeeds when an HTTPS request to
// baseURL gets any HTTP response (TLS verified).
func ProbeDAKboard(client *http.Client, baseURL string) Online {
	return func(ctx context.Context) bool {
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, baseURL+"/", nil)
		if err != nil {
			return false
		}
		resp, err := client.Do(req)
		if err != nil {
			return false
		}
		resp.Body.Close()
		return true
	}
}
