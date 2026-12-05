package display

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func fakeDRM(t *testing.T, status, modes string) string {
	dir := t.TempDir()
	c := filepath.Join(dir, "card0-HDMI-A-1")
	os.MkdirAll(c, 0o755)
	os.WriteFile(filepath.Join(c, "status"), []byte(status+"\n"), 0o644)
	os.WriteFile(filepath.Join(c, "modes"), []byte(modes), 0o644)
	return dir
}

func TestModes(t *testing.T) {
	dir := fakeDRM(t, "connected", "1920x1080\n1920x1080\n1280x720\n1920x1080i\n")
	if got := Modes(dir); !reflect.DeepEqual(got, []string{"1920x1080", "1280x720", "1920x1080i"}) {
		t.Fatalf("got %v", got)
	}
	if Modes(fakeDRM(t, "disconnected", "1920x1080\n")) != nil {
		t.Fatal("disconnected display has modes")
	}
}

func TestAutoMode(t *testing.T) {
	cases := []struct {
		modes []string
		want  string
	}{
		{nil, ""},
		{[]string{"1920x1080", "1280x720"}, ""},
		{[]string{"1366x768", "1920x1080"}, ""},
		{[]string{"1080x1920"}, ""},
		{[]string{"3840x2160", "2560x1440", "1920x1080i", "1920x1080", "1280x720"}, "1920x1080"},
		{[]string{"3840x2160", "3840x2160"}, ""},
	}
	for _, c := range cases {
		if got := AutoMode(c.modes); got != c.want {
			t.Errorf("AutoMode(%v) = %q, want %q", c.modes, got, c.want)
		}
	}
}

func TestChooseMode(t *testing.T) {
	modes := []string{"3840x2160", "1920x1080", "1280x720"}
	if got := ChooseMode("3840x2160", modes); got != "" {
		t.Errorf("preferred choice gave %q", got)
	}
	if got := ChooseMode("1280x720", modes); got != "1280x720" {
		t.Errorf("got %q", got)
	}
	if got := ChooseMode("800x600", modes); got != "1920x1080" {
		t.Errorf("missing choice gave %q, want auto", got)
	}
}

func TestMemoryWarning(t *testing.T) {
	if MemoryWarning("1920x1080", 427) != "" || MemoryWarning("3840x2160", 3800) != "" {
		t.Fatal("unexpected warning")
	}
	if MemoryWarning("3840x2160", 427) == "" {
		t.Fatal("no warning for 4K on 512 MB")
	}
}
