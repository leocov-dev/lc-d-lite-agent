package identity

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeDevice(t *testing.T, p Paths) {
	t.Helper()
	os.MkdirAll(filepath.Join(p.Dir, "identity"), 0o700)
	os.WriteFile(p.DeviceJSON(), []byte(`{
	  "device_uuid": "3f1c2b4a-5d6e-4f70-8a9b-0c1d2e3f4a5b",
	  "api_base_url": "https://kiosk.test/api/v1/",
	  "mqtt": {"url": "mqtts://kiosk.test:8883", "username": "u", "client_id": "c", "topic_prefix": "kiosk/x"},
	  "config": {"config_version": 3, "device_name": "Lobby", "heartbeat_interval_s": 60}
	}`), 0o644)
	os.WriteFile(p.Token(), []byte("dt_secret\n"), 0o600)
}

func TestLoad(t *testing.T) {
	p := Paths{Dir: t.TempDir()}
	if _, err := Load(p); err == nil {
		t.Fatal("expected error without files")
	}
	writeDevice(t, p)
	id, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if id.Token != "dt_secret" || id.APIBaseURL != "https://kiosk.test/api/v1" || id.TopicPrefix != "kiosk/x" {
		t.Fatalf("%+v", id)
	}
	os.WriteFile(p.DeviceJSON(), []byte(`{"device_uuid": 1}`), 0o644)
	if _, err := Load(p); err == nil || strings.Contains(err.Error(), "dt_secret") {
		t.Fatalf("bad device.json: %v", err)
	}
}

func TestApplied(t *testing.T) {
	p := Paths{Dir: t.TempDir()}
	writeDevice(t, p)
	id, _ := Load(p)
	if c, _ := LoadApplied(p, id); c.Version() != 3 {
		t.Fatalf("initial: %v", c)
	}
	if err := SaveApplied(p, Config{"config_version": 4.0, "device_name": "L", "heartbeat_interval_s": 30.0, "display": map[string]any{"rotation": 90.0}}); err != nil {
		t.Fatal(err)
	}
	c, _ := LoadApplied(p, id)
	if c.Version() != 4 || c["display"] == nil {
		t.Fatalf("saved: %v", c)
	}
	os.WriteFile(p.AppliedConfig(), []byte("{broken"), 0o644)
	if c, warn := LoadApplied(p, id); c.Version() != 3 || warn == nil {
		t.Fatalf("broken file: %v %v", c, warn)
	}
}

func TestValid(t *testing.T) {
	cases := map[string]bool{
		`{"config_version":1,"device_name":"x","heartbeat_interval_s":60}`: true,
		`{"config_version":1,"device_name":"x","heartbeat_interval_s":5}`:  false,
		`{"config_version":0,"device_name":"x","heartbeat_interval_s":60}`: false,
		`{"config_version":1,"heartbeat_interval_s":60}`:                   false,
	}
	for s, want := range cases {
		var c Config
		if err := jsonUnmarshal(s, &c); err != nil {
			t.Fatal(err)
		}
		if c.Valid() != want {
			t.Errorf("%s: want %v", s, want)
		}
	}
}
