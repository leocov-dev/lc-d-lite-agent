package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCompleteMarker(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	if s.Complete() {
		t.Fatal("complete before marking")
	}
	if err := s.MarkComplete(); err != nil {
		t.Fatal(err)
	}
	if !s.Complete() {
		t.Fatal("not complete after marking")
	}
}

func TestSaveTimezoneKeepsOtherKeys(t *testing.T) {
	dir := t.TempDir()
	s := &Store{Dir: dir}
	os.MkdirAll(filepath.Join(dir, "d-lite"), 0o755)
	os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"orientation": 90, "timezone": "UTC"}`), 0o644)
	if err := s.SaveTimezone("Europe/Berlin"); err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	b, _ := os.ReadFile(filepath.Join(dir, settingsFile))
	if err := json.Unmarshal(b, &m); err != nil || m["timezone"] != "Europe/Berlin" || m["orientation"] != float64(90) {
		t.Fatalf("%s %v", b, err)
	}
}

func TestSaveTimezoneNewFile(t *testing.T) {
	dir := t.TempDir()
	if err := (&Store{Dir: dir}).SaveTimezone("America/New_York"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, settingsFile))
	var m map[string]any
	json.Unmarshal(b, &m)
	if m["timezone"] != "America/New_York" {
		t.Fatalf("%s", b)
	}
}

func TestSaveAdminPasswordHash(t *testing.T) {
	dir := t.TempDir()
	s := &Store{Dir: dir}
	if err := s.SaveAdminPasswordHash("plain"); err == nil {
		t.Fatal("accepted a non-hash")
	}
	if err := s.SaveAdminPasswordHash("$6$salt$abc"); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(dir, hashFile))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v", fi, err)
	}
}
