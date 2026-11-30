package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"lcdcr/edge/agent/internal/backoff"
	"lcdcr/edge/agent/internal/mqttconn"
)

const (
	devUUID = "3f1c2b4a-5d6e-4f70-8a9b-0c1d2e3f4a5b"
	token   = "dt_test_secret_token"
	prefix  = "kiosk/" + devUUID
)

// --- fake MQTT ---

type pub struct {
	Topic   string
	QoS     byte
	Retain  bool
	Payload map[string]any
}

type okAck struct{}

func (okAck) Wait(time.Duration) bool { return true }

type fakeConn struct {
	mu          sync.Mutex
	failFirst   int // Connect fails this many times
	alwaysFail  bool
	connects    int
	subs        []string
	pubs        []pub
	disconnects int
	msgs        chan mqttconn.Message
	lost        chan error
}

func newFake() *fakeConn {
	return &fakeConn{msgs: make(chan mqttconn.Message, 16), lost: make(chan error, 1)}
}

func (f *fakeConn) Connect(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.connects++
	if f.alwaysFail || f.connects <= f.failFirst {
		return errors.New("connection refused")
	}
	return nil
}
func (f *fakeConn) Subscribe(t string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.subs = append(f.subs, t)
	return nil
}
func (f *fakeConn) Publish(t string, qos byte, retain bool, b []byte) mqttconn.Ack {
	var m map[string]any
	json.Unmarshal(b, &m)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pubs = append(f.pubs, pub{t, qos, retain, m})
	return okAck{}
}
func (f *fakeConn) Disconnect() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.disconnects++
}
func (f *fakeConn) Messages() <-chan mqttconn.Message { return f.msgs }
func (f *fakeConn) Lost() <-chan error                { return f.lost }

func (f *fakeConn) published(topic string) []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []map[string]any
	for _, p := range f.pubs {
		if p.Topic == topic {
			out = append(out, p.Payload)
		}
	}
	return out
}

func (f *fakeConn) acks(cmdID string) []string {
	var r []string
	for _, e := range f.published(prefix + "/events") {
		if e["type"] == "command_ack" && e["command_id"] == cmdID {
			r = append(r, e["command_result"].(string))
		}
	}
	return r
}

// --- fake REST server ---

type server struct {
	mu         sync.Mutex
	config     map[string]any
	heartbeats int
	events     []map[string]any
	badAuth    int
}

func (s *server) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+token {
			s.badAuth++
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/api/v1/devices/config":
			json.NewEncoder(w).Encode(map[string]any{"config": s.config, "server_time": "2026-11-30T00:00:00.000Z"})
		case "/api/v1/devices/heartbeat":
			s.heartbeats++
			w.WriteHeader(204)
		case "/api/v1/devices/events":
			var ev map[string]any
			json.NewDecoder(r.Body).Decode(&ev)
			s.events = append(s.events, ev)
			w.WriteHeader(202)
		default:
			w.WriteHeader(404)
		}
	})
}

func (s *server) setConfig(v int, hb int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.config = map[string]any{"config_version": v, "device_name": "Lobby", "heartbeat_interval_s": hb, "display": map[string]any{"rotation": 0}}
}

// --- harness ---

type harness struct {
	t       *testing.T
	dir     string
	conn    *fakeConn
	srv     *server
	logs    *syncBuf
	reboots chan struct{}
	cancel  context.CancelFunc
	done    chan error
}

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func start(t *testing.T, conn *fakeConn, tweak func(*Options)) *harness {
	t.Helper()
	srv := &server{}
	srv.setConfig(1, 60)
	hs := httptest.NewServer(srv.handler())
	t.Cleanup(hs.Close)

	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "identity"), 0o700)
	os.MkdirAll(filepath.Join(dir, "provisioning"), 0o755)
	device, _ := json.Marshal(map[string]any{
		"device_uuid": devUUID, "device_name": "Lobby", "api_base_url": hs.URL + "/api/v1",
		"mqtt":   map[string]any{"url": "mqtt://broker.test:1883", "username": devUUID, "client_id": devUUID, "topic_prefix": prefix},
		"config": map[string]any{"config_version": 1, "device_name": "Lobby", "heartbeat_interval_s": 60},
	})
	os.WriteFile(filepath.Join(dir, "device.json"), device, 0o644)
	os.WriteFile(filepath.Join(dir, "identity", "device_token"), []byte(token+"\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "identity", "device_uuid"), []byte(devUUID+"\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "provisioning", "complete"), []byte("x\n"), 0o644)

	h := &harness{t: t, dir: dir, conn: conn, srv: srv, logs: &syncBuf{}, reboots: make(chan struct{}, 4), done: make(chan error, 1)}
	o := Options{
		DataDir: dir, Version: "0.1.0-test",
		NewConn:        func(mqttconn.Options) Conn { return conn },
		Reboot:         func(context.Context) error { h.reboots <- struct{}{}; return nil },
		TimeSynced:     func() bool { return true },
		Backoff:        &backoff.Backoff{Base: 5 * time.Millisecond, Max: 20 * time.Millisecond},
		FirstHeartbeat: time.Hour,
		RebootFlush:    50 * time.Millisecond,
	}
	if tweak != nil {
		tweak(&o)
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	log := slog.New(slog.NewTextHandler(h.logs, nil))
	go func() { h.done <- Run(ctx, o, log) }()
	t.Cleanup(h.stop)
	return h
}

func (h *harness) stop() {
	if h.cancel == nil {
		return
	}
	h.cancel()
	h.cancel = nil
	select {
	case err := <-h.done:
		if err != nil {
			h.t.Errorf("Run: %v", err)
		}
	case <-time.After(3 * time.Second):
		h.t.Error("agent did not stop")
	}
	if strings.Contains(h.logs.String(), token) {
		h.t.Error("device token leaked to logs")
	}
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (h *harness) send(sub string, v any) {
	b, _ := json.Marshal(v)
	h.conn.msgs <- mqttconn.Message{Topic: prefix + "/" + sub, Payload: b}
}

func cmd(id, typ string, ttl time.Duration) map[string]any {
	n := time.Now().UTC()
	return map[string]any{"command_id": id, "type": typ, "issued_at": n.Format(time.RFC3339Nano), "expires_at": n.Add(ttl).Format(time.RFC3339Nano)}
}

// applied waits until config v is saved and its config_applied event published.
func (h *harness) applied(v float64) {
	h.t.Helper()
	eventually(h.t, "config applied", func() bool {
		if h.appliedVersion() != v {
			return false
		}
		for _, e := range h.conn.published(prefix + "/events") {
			if e["type"] == "config_applied" && e["config_version"] == v {
				return true
			}
		}
		return false
	})
}

func (h *harness) appliedVersion() float64 {
	b, err := os.ReadFile(filepath.Join(h.dir, "agent", "config.json"))
	if err != nil {
		return 0
	}
	var c map[string]any
	json.Unmarshal(b, &c)
	v, _ := c["config_version"].(float64)
	return v
}

// --- tests ---

func TestConnectSubscribesAnnouncesAndSyncsConfig(t *testing.T) {
	conn := newFake()
	h := start(t, conn, nil)
	h.srv.setConfig(2, 30)
	h.applied(2)

	conn.mu.Lock()
	subs := strings.Join(conn.subs, ",")
	conn.mu.Unlock()
	if subs != prefix+"/commands,"+prefix+"/image/available,"+prefix+"/metadata" {
		t.Fatalf("subs: %s", subs)
	}
	st := conn.published(prefix + "/status")
	if len(st) == 0 || st[0]["state"] != "online" || st[0]["software_version"] != "0.1.0-test" {
		t.Fatalf("status: %v", st)
	}
	var types []string
	for _, e := range conn.published(prefix + "/events") {
		types = append(types, e["type"].(string))
	}
	if strings.Join(types, ",") != "boot,config_applied" { // boot was queued before the connection
		t.Fatalf("events: %v", types)
	}

	// metadata with a newer version triggers a fetch; an older one does not.
	h.srv.setConfig(3, 30)
	h.send("metadata", map[string]any{"config_version": 3, "updated_at": "2026-11-30T00:00:00.000Z"})
	h.applied(3)
	h.srv.setConfig(9, 30)
	h.send("metadata", map[string]any{"config_version": 2, "updated_at": "2026-11-30T00:00:00.000Z"})
	time.Sleep(50 * time.Millisecond)
	if h.appliedVersion() != 3 {
		t.Fatal("stale metadata should not trigger a fetch")
	}

	h.stop()
	st = conn.published(prefix + "/status")
	if last := st[len(st)-1]; last["state"] != "offline" || !conn.pubs[len(conn.pubs)-1].Retain {
		t.Fatalf("shutdown status: %v", last)
	}
}

func TestCommands(t *testing.T) {
	conn := newFake()
	h := start(t, conn, nil)
	eventually(t, "connected", func() bool { return len(conn.published(prefix+"/status")) > 0 })

	h.send("commands", cmd("11111111-1111-4111-8111-111111111111", "identify", time.Minute))
	h.send("commands", cmd("22222222-2222-4222-8222-222222222222", "selfdestruct", time.Minute))
	h.send("commands", cmd("33333333-3333-4333-8333-333333333333", "restart", -time.Second))
	h.send("commands", cmd("44444444-4444-4444-8444-444444444444", "refresh", time.Minute))
	h.send("commands", cmd("55555555-5555-4555-8555-555555555555", "restart", time.Minute))
	h.send("commands", cmd("55555555-5555-4555-8555-555555555555", "restart", time.Minute)) // redelivery

	select {
	case <-h.reboots:
	case <-time.After(2 * time.Second):
		t.Fatal("restart did not reboot")
	}
	eventually(t, "acks", func() bool { return len(conn.acks("44444444-4444-4444-8444-444444444444")) == 2 })
	want := map[string]string{
		"11111111-1111-4111-8111-111111111111": "rejected",
		"22222222-2222-4222-8222-222222222222": "rejected",
		"33333333-3333-4333-8333-333333333333": "",
		"44444444-4444-4444-8444-444444444444": "accepted,completed",
		"55555555-5555-4555-8555-555555555555": "accepted,completed",
	}
	for id, w := range want {
		if got := strings.Join(conn.acks(id), ","); got != w {
			t.Errorf("%s: acks %q, want %q", id, got, w)
		}
	}
	select {
	case <-h.reboots:
		t.Fatal("redelivered restart rebooted twice")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestReregisterRemovesCredentialsOnly(t *testing.T) {
	conn := newFake()
	h := start(t, conn, nil)
	h.srv.setConfig(2, 60)
	h.applied(2)

	h.send("commands", cmd("66666666-6666-4666-8666-666666666666", "reregister", time.Minute))
	select {
	case <-h.reboots:
	case <-time.After(2 * time.Second):
		t.Fatal("reregister did not reboot")
	}
	for _, gone := range []string{"provisioning/complete", "identity/device_token", "agent/config.json"} {
		if _, err := os.Stat(filepath.Join(h.dir, gone)); !os.IsNotExist(err) {
			t.Errorf("%s still present", gone)
		}
	}
	for _, kept := range []string{"identity/device_uuid", "device.json"} {
		if _, err := os.Stat(filepath.Join(h.dir, kept)); err != nil {
			t.Errorf("%s removed", kept)
		}
	}
	if got := strings.Join(conn.acks("66666666-6666-4666-8666-666666666666"), ","); got != "accepted,completed" {
		t.Fatalf("acks %q", got)
	}
}

func TestRetriesWithBackoff(t *testing.T) {
	conn := newFake()
	conn.failFirst = 3
	start(t, conn, nil)
	eventually(t, "connected after retries", func() bool { return len(conn.published(prefix+"/status")) > 0 })
	conn.mu.Lock()
	defer conn.mu.Unlock()
	if conn.connects != 4 {
		t.Fatalf("connects = %d", conn.connects)
	}
}

func TestReconnectsAfterLoss(t *testing.T) {
	conn := newFake()
	start(t, conn, nil)
	eventually(t, "connected", func() bool { return len(conn.published(prefix+"/status")) == 1 })
	conn.lost <- errors.New("EOF")
	eventually(t, "reconnected", func() bool { return len(conn.published(prefix+"/status")) == 2 })
}

func TestRESTFallbackWhenBrokerUnreachable(t *testing.T) {
	conn := newFake()
	conn.alwaysFail = true
	h := start(t, conn, func(o *Options) { o.FirstHeartbeat = 20 * time.Millisecond })
	eventually(t, "REST heartbeat and boot event", func() bool {
		h.srv.mu.Lock()
		defer h.srv.mu.Unlock()
		return h.srv.heartbeats >= 1 && len(h.srv.events) == 1 && h.srv.events[0]["type"] == "boot"
	})
	h.srv.mu.Lock()
	defer h.srv.mu.Unlock()
	if h.srv.badAuth != 0 {
		t.Fatal("REST calls without the device token")
	}
}

func TestMissingIdentityFails(t *testing.T) {
	err := Run(context.Background(), Options{DataDir: t.TempDir()}, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)))
	if err == nil {
		t.Fatal("expected an error without device.json")
	}
}
