package sysinfo

import "testing"

func TestParseWireless(t *testing.T) {
	s := "Inter-| sta-|   Quality        |\n face | tus | link level noise |\n wlan0: 0000   54.  -56.  -256        0\n"
	if v, ok := parseWireless(s, "wlan0"); !ok || v != -56 {
		t.Fatalf("got %d %v", v, ok)
	}
	if _, ok := parseWireless(s, "wlan1"); ok {
		t.Fatal("wlan1 should be absent")
	}
}
