package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lcdcr/edge/portal/internal/uuid"
)

func TestUUIDCreatedOnceAndPersisted(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	id, created, err := s.LoadOrCreateUUID()
	if err != nil || !created || !uuid.IsV4(id) {
		t.Fatalf("first: id=%q created=%v err=%v", id, created, err)
	}
	id2, created2, err := s.LoadOrCreateUUID()
	if err != nil || created2 || id2 != id {
		t.Fatalf("second: id=%q created=%v err=%v", id2, created2, err)
	}
	st, _ := os.Stat(filepath.Join(s.Dir, "identity"))
	if st.Mode().Perm() != 0o700 {
		t.Errorf("identity dir perm %v", st.Mode().Perm())
	}
}

func TestMalformedUUIDIsAnError(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	os.MkdirAll(filepath.Join(s.Dir, "identity"), 0o700)
	os.WriteFile(filepath.Join(s.Dir, uuidFile), []byte("not-a-uuid\n"), 0o644)
	if _, _, err := s.LoadOrCreateUUID(); err == nil {
		t.Fatal("expected error")
	}
}

func TestSaveRegistrationAndComplete(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	if s.Complete() {
		t.Fatal("complete before marker")
	}
	tok := "dt_" + strings.Repeat("a", 43)
	err := s.SaveRegistration(tok, Device{DeviceUUID: uuid.NewV4(), DeviceName: "Lobby",
		APIBaseURL: "https://x/api/v1", MQTT: json.RawMessage(`{"url":"mqtts://x"}`), Config: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(filepath.Join(s.Dir, tokenFile))
	if st.Mode().Perm() != 0o600 {
		t.Errorf("token perm %v", st.Mode().Perm())
	}
	b, _ := os.ReadFile(filepath.Join(s.Dir, deviceFile))
	if strings.Contains(string(b), tok) {
		t.Error("token leaked into device.json")
	}
	var d Device
	if err := json.Unmarshal(b, &d); err != nil || d.DeviceName != "Lobby" || d.RegisteredAt == "" {
		t.Fatalf("device.json: %s %v", b, err)
	}
	if err := s.MarkComplete(); err != nil || !s.Complete() {
		t.Fatalf("MarkComplete: %v", err)
	}
	// No temp files left behind.
	filepath.Walk(s.Dir, func(p string, _ os.FileInfo, _ error) error {
		if strings.Contains(filepath.Base(p), ".tmp-") {
			t.Errorf("leftover temp file %s", p)
		}
		return nil
	})
}
