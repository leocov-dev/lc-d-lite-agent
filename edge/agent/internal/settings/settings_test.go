package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultsWhenMissing(t *testing.T) {
	st := &Store{Dir: t.TempDir()}
	s, _, err := st.Get()
	if err != nil || s.Orientation != 0 || s.VideoMode != "" || len(s.Schedules) != 0 {
		t.Fatalf("got %+v, %v", s, err)
	}
}

func TestSaveNotifiesAndPersists(t *testing.T) {
	dir := t.TempDir()
	st := &Store{Dir: dir}
	_, ch, _ := st.Get()
	want := Settings{Orientation: 90, VideoMode: "1920x1080", Timezone: "America/New_York",
		Schedules: []Schedule{{Days: []int{1, 2, 3, 4, 5}, OnTime: "6:30", OffTime: "22:00"}}}
	if err := st.Save(want); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ch:
	default:
		t.Fatal("no change notification")
	}
	got, _, err := (&Store{Dir: dir}).Get()
	if err != nil || got.Orientation != 90 || got.VideoMode != want.VideoMode || got.Timezone != want.Timezone ||
		len(got.Schedules) != 1 || got.Schedules[0].OnTime != "6:30" {
		t.Fatalf("reloaded %+v, %v", got, err)
	}
	fi, _ := os.Stat(filepath.Join(dir, file))
	if fi.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v", fi.Mode())
	}
}

func TestCorruptFileGivesDefaults(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "d-lite"), 0o755)
	os.WriteFile(filepath.Join(dir, file), []byte(`{"orientation": 45}`), 0o644)
	s, _, err := (&Store{Dir: dir}).Get()
	if err == nil || s.Orientation != 0 {
		t.Fatalf("got %+v, %v", s, err)
	}
}

func TestValidate(t *testing.T) {
	bad := []Settings{
		{Orientation: 45},
		{VideoMode: "big"},
		{VideoMode: "1920x1080@60"},
		{VideoMode: "1920x1080; rm -rf"},
		{Timezone: "Mars/Olympus"},
		{Schedules: []Schedule{{OnTime: "25:00", OffTime: "1:00"}}},
		{Schedules: []Schedule{{OnTime: "7:00", OffTime: "7:00"}}},
		{Schedules: []Schedule{{Days: []int{7}, OnTime: "7:00", OffTime: "8:00"}}},
		{Schedules: []Schedule{{Days: []int{1, 1}, OnTime: "7:00", OffTime: "8:00"}}},
	}
	for _, s := range bad {
		if s.Validate() == nil {
			t.Errorf("accepted %+v", s)
		}
	}
	if err := (Settings{Orientation: 270, VideoMode: "3840x2160", Timezone: "Europe/Berlin"}).Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestRotation(t *testing.T) {
	for deg, want := range map[int]int{0: 0, 90: 3, 180: 2, 270: 1} {
		if got := (Settings{Orientation: deg}).Rotation(); got != want {
			t.Errorf("%d° -> %d, want %d", deg, got, want)
		}
	}
}

func TestReloadSeesExternalWrite(t *testing.T) {
	dir := t.TempDir()
	st := &Store{Dir: dir}
	_, ch, _ := st.Get()
	os.MkdirAll(filepath.Join(dir, "d-lite"), 0o755)
	os.WriteFile(filepath.Join(dir, file), []byte(`{"timezone": "Europe/Berlin"}`), 0o644)
	if err := st.Reload(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ch:
	default:
		t.Fatal("no notification")
	}
	s, ch2, _ := st.Get()
	if s.Timezone != "Europe/Berlin" {
		t.Fatalf("%+v", s)
	}
	st.Reload() // unchanged: no notification
	select {
	case <-ch2:
		t.Fatal("notified without change")
	default:
	}
}
