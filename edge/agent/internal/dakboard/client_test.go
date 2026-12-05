package dakboard

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// Replies below are the shapes captured from dakboard.com on 2026-12-04.
const (
	linkPage   = `<script>function checkForLink(){ $.getJSON("/api/2/link?code=ZCKGBX", function (data) {}); }</script>`
	linkDone   = `{"result":200,"serial":"DB226DD4","id":"345c1136dcbc","location":"https://dakboard.com/display/uuid/6b1337aa-bb"}`
	assigned   = `{"status":"ok","data":{"status":"assigned","display_url":"https://dakboard.com/display/uuid/6b1337aa-bb"}}`
	unassigned = `{"status":"ok","data":{"status":"unassigned"}}`
	badCreds   = `{"status":"error","code":401,"message":"Invalid serial number or ID"}`
)

func server(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return New(ts.URL, "test-agent")
}

func TestNewLinkCode(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/link/DAKOS" {
			t.Errorf("path %s", r.URL.Path)
		}
		io.WriteString(w, linkPage)
	})
	code, err := c.NewLinkCode(context.Background())
	if err != nil || code != "ZCKGBX" {
		t.Fatalf("code %q err %v", code, err)
	}
}

func TestNewLinkCodeMissing(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "<html></html>") })
	if _, err := c.NewLinkCode(context.Background()); err == nil {
		t.Fatal("want error")
	}
}

func TestPollLink(t *testing.T) {
	reply := `{"result":404}`
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/2/link" || r.URL.Query().Get("code") != "ZCKGBX" {
			t.Errorf("url %s", r.URL)
		}
		w.Header().Set("Content-Type", "text/html") // as the real server does
		io.WriteString(w, reply)
	})
	id, err := c.PollLink(context.Background(), "ZCKGBX")
	if id != nil || err != nil {
		t.Fatalf("pending: id %v err %v", id, err)
	}
	reply = linkDone
	id, err = c.PollLink(context.Background(), "ZCKGBX")
	if err != nil || id == nil || id.Serial != "DB226DD4" || id.ID != "345c1136dcbc" || id.DisplayURL != "https://dakboard.com/display/uuid/6b1337aa-bb" {
		t.Fatalf("linked: id %+v err %v", id, err)
	}
}

func TestPollLinkRejectsBadIdentity(t *testing.T) {
	for _, body := range []string{
		`{"result":200,"serial":"DB22;rm","id":"345c","location":"https://dakboard.com/x"}`,
		`{"result":200,"serial":"DB22","id":"zz","location":"https://dakboard.com/x"}`,
		`{"result":200,"serial":"DB22","id":"345c","location":"http://dakboard.com/x"}`,
		`{"result":200,"serial":"DB22","id":"345c","location":"https://dakboard.com.evil.net/x"}`,
		`{"result":500}`,
	} {
		c := server(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) })
		if id, err := c.PollLink(context.Background(), "X"); err == nil {
			t.Errorf("%s: want error, got %+v", body, id)
		}
	}
}

func TestConnect(t *testing.T) {
	reply, status := assigned, 200
	var form url.Values
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/2/devices/connect" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		r.ParseForm()
		form = r.PostForm
		w.WriteHeader(status)
		io.WriteString(w, reply)
	})
	rep := Report{
		Serial: "DB226DD4", ID: "345c1136dcbc", IPAddrs: []string{"10.0.1.5", "fd00::5"},
		Release: "0.01", DeviceModel: "Raspberry Pi Zero 2 W Rev 1.0", MonitorModel: "LG Monitor",
		WiFiStrength: "-52", Config: map[string]any{"timezone": "America/New_York"},
	}
	got, err := c.Connect(context.Background(), rep)
	if err != nil || !got.Assigned || got.DisplayURL != "https://dakboard.com/display/uuid/6b1337aa-bb" {
		t.Fatalf("assigned: %+v %v", got, err)
	}
	want := map[string]string{
		"serial_num": "DB226DD4", "id": "345c1136dcbc", "ip_addr": "10.0.1.5 fd00::5", "release": "0.01",
		"device_model": "Raspberry Pi Zero 2 W Rev 1.0", "monitor_model": "LG Monitor", "wifi_strength": "-52",
		"config": `{"timezone":"America/New_York"}`,
	}
	for k, v := range want {
		if form.Get(k) != v {
			t.Errorf("form %s = %q, want %q", k, form.Get(k), v)
		}
	}

	reply = unassigned
	if got, err = c.Connect(context.Background(), rep); err != nil || got.Assigned {
		t.Fatalf("unassigned: %+v %v", got, err)
	}

	reply, status = badCreds, 401
	if _, err = c.Connect(context.Background(), rep); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("401: %v", err)
	}

	reply, status = "oops", 502
	var he *HTTPError
	if _, err = c.Connect(context.Background(), rep); !errors.As(err, &he) || he.Status != 502 {
		t.Fatalf("502: %v", err)
	}

	reply, status = `{"status":"ok","data":{"status":"assigned","display_url":"https://example.com/x"}}`, 200
	if _, err = c.Connect(context.Background(), rep); err == nil {
		t.Fatal("foreign display URL accepted")
	}
}
