//go:build e2e

// End-to-end against a real management server (REST + embedded broker) with
// the real paho connection. Run via scripts/e2e.sh, which starts the server.
package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lcdcr/edge/agent/internal/uuid"
)

type e2e struct {
	t     *testing.T
	base  string
	admin string
}

func (e *e2e) call(method, path, auth string, body any, out any) int {
	e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.base+path, rd)
	req.Header.Set("Content-Type", "application/json")
	if auth != "" {
		req.Header.Set("Authorization", "Bearer "+auth)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	if out != nil {
		json.NewDecoder(res.Body).Decode(out)
	}
	return res.StatusCode
}

type detail struct {
	Online        bool             `json:"online"`
	LastHeartbeat map[string]any   `json:"last_heartbeat"`
	Config        map[string]any   `json:"config"`
	Events        []map[string]any `json:"events"`
}

func (e *e2e) detail(id string) detail {
	var d detail
	e.call("GET", "/api/v1/admin/devices/"+id, e.admin, nil, &d)
	return d
}

func (d detail) has(typ, field, value string) bool {
	for _, ev := range d.Events {
		if ev["type"] == typ && (field == "" || fmt.Sprint(ev["data"].(map[string]any)[field]) == value) {
			return true
		}
	}
	return false
}

func TestE2E(t *testing.T) {
	e := &e2e{t: t, base: os.Getenv("E2E_BASE_URL"), admin: os.Getenv("E2E_ADMIN_TOKEN")}
	if e.base == "" || e.admin == "" {
		t.Skip("E2E_BASE_URL and E2E_ADMIN_TOKEN not set")
	}

	// Register like the portal does.
	var code struct{ Code string }
	if s := e.call("POST", "/api/v1/admin/pairing-codes", e.admin, map[string]any{}, &code); s != 201 {
		t.Fatalf("pairing code: %d", s)
	}
	id := uuid.NewV4()
	var reg map[string]any
	if s := e.call("POST", "/api/v1/devices/register", "", map[string]any{
		"device_uuid": id, "device_name": "e2e", "hardware_model": "raspberry-pi-zero-2-w", "software_version": "0.1.0-e2e",
		"capabilities": map[string]any{"display_width": 1920, "display_height": 1080, "wifi": true}, "pairing_code": code.Code,
	}, &reg); s != 201 {
		t.Fatalf("register: %d", s)
	}
	token := reg["device_token"].(string)
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "identity"), 0o700)
	os.MkdirAll(filepath.Join(dir, "provisioning"), 0o755)
	delete(reg, "device_token")
	reg["device_name"] = "e2e"
	device, _ := json.Marshal(reg)
	os.WriteFile(filepath.Join(dir, "device.json"), device, 0o644)
	os.WriteFile(filepath.Join(dir, "identity", "device_token"), []byte(token+"\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "provisioning", "complete"), []byte("x\n"), 0o644)

	logs := &syncBuf{}
	reboots := make(chan struct{}, 2)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, Options{
			DataDir: dir, Version: "0.1.0-e2e", TimeSynced: func() bool { return true },
			Reboot:         func(context.Context) error { reboots <- struct{}{}; return nil },
			FirstHeartbeat: 300 * time.Millisecond,
		}, slog.New(slog.NewTextHandler(io.MultiWriter(logs, os.Stderr), nil)))
	}()
	t.Cleanup(func() { e.call("POST", "/api/v1/admin/devices/"+id+"/revoke", e.admin, nil, nil) })

	wait := func(what string, cond func(detail) bool) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for !cond(e.detail(id)) {
			if time.Now().After(deadline) {
				t.Fatalf("timed out: %s", what)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}

	wait("online, boot event, heartbeat", func(d detail) bool {
		return d.Online && d.has("boot", "", "") && d.LastHeartbeat != nil
	})

	if s := e.call("PATCH", "/api/v1/admin/devices/"+id+"/config", e.admin, map[string]any{"rotation": 90}, nil); s != 200 {
		t.Fatalf("patch config: %d", s)
	}
	wait("config_applied v2", func(d detail) bool { return d.has("config_applied", "config_version", "2") })
	applied, _ := os.ReadFile(filepath.Join(dir, "agent", "config.json"))
	if !strings.Contains(string(applied), `"rotation": 90`) {
		t.Fatalf("applied config: %s", applied)
	}

	var c struct {
		CommandID string `json:"command_id"`
	}
	e.call("POST", "/api/v1/admin/devices/"+id+"/commands", e.admin, map[string]any{"type": "identify"}, &c)
	wait("identify rejected", func(d detail) bool { return d.has("command_ack", "command_result", "rejected") })

	e.call("POST", "/api/v1/admin/devices/"+id+"/commands", e.admin, map[string]any{"type": "restart"}, &c)
	select {
	case <-reboots:
	case <-time.After(10 * time.Second):
		t.Fatal("restart did not reboot")
	}
	wait("restart acks", func(d detail) bool { return d.has("command_ack", "command_result", "completed") })

	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	wait("offline after clean stop", func(d detail) bool { return !d.Online })
	if strings.Contains(logs.String(), token) {
		t.Fatal("device token leaked to logs")
	}
}
