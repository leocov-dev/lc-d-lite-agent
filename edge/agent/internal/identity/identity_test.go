package identity

import (
	"os"
	"path/filepath"
	"testing"

	"lcdcr/edge/agent/internal/dakboard"
)

func TestRoundTrip(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	if id, err := s.Load(); id != nil || err != nil {
		t.Fatalf("empty: %v %v", id, err)
	}
	want := &dakboard.Identity{Serial: "DB226DD4", ID: "345c1136dcbc", DisplayURL: "https://dakboard.com/display/uuid/x"}
	if err := s.Save(want); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(s.Dir, file))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v err %v", fi.Mode(), err)
	}
	got, err := s.Load()
	if err != nil || *got != *want {
		t.Fatalf("got %+v err %v", got, err)
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	if id, err := s.Load(); id != nil || err != nil {
		t.Fatalf("cleared: %v %v", id, err)
	}
	if err := s.Clear(); err != nil {
		t.Fatalf("clear twice: %v", err)
	}
}

func TestRejectsBad(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	if err := s.Save(&dakboard.Identity{Serial: "x;y", ID: "1", DisplayURL: "https://dakboard.com/"}); err == nil {
		t.Fatal("saved bad serial")
	}
	os.MkdirAll(filepath.Join(s.Dir, "dakboard"), 0o700)
	os.WriteFile(filepath.Join(s.Dir, file), []byte("{garbage"), 0o600)
	if _, err := s.Load(); err == nil {
		t.Fatal("loaded garbage")
	}
}
