package sysinfo

import "testing"

func TestParseWireless(t *testing.T) {
	s := "Inter-| sta-|   Quality        |   Discarded packets\n" +
		" face | tus | link level noise |  nwid  crypt   frag\n" +
		" wlan0: 0000   54.  -56.  -256        0      0      0\n"
	if v, ok := parseWireless(s, "wlan0"); !ok || v != -56 {
		t.Fatalf("%d %v", v, ok)
	}
	if _, ok := parseWireless(s, "wlan1"); ok {
		t.Fatal("wlan1")
	}
	if _, ok := parseWireless(" wlan0: 0000 0. 0. -256\n", "wlan0"); ok {
		t.Fatal("zero level accepted")
	}
}

func edid(desc ...[]byte) []byte {
	b := make([]byte, 128)
	copy(b, "\x00\xff\xff\xff\xff\xff\xff\x00")
	b[8], b[9] = 0x1e, 0x6d // "GSM" (LG)
	for i, d := range desc {
		copy(b[54+18*i:], d)
	}
	return b
}

func TestEDIDName(t *testing.T) {
	name := append([]byte{0, 0, 0, 0xFC, 0}, []byte("LG MON SSCR2\n")...)
	if got := edidName(edid(name)); got != "LG MON SSCR2" {
		t.Fatalf("name %q", got)
	}
	if got := edidName(edid()); got != "GSM" {
		t.Fatalf("fallback %q", got)
	}
	if got := edidName([]byte("short")); got != "" {
		t.Fatalf("short %q", got)
	}
}

func TestParseSwap(t *testing.T) {
	tot, free, ok := parseSwap("MemTotal: 435192 kB\nSwapTotal:        196604 kB\nSwapFree:          98304 kB\n")
	if !ok || tot != 191 || free != 96 {
		t.Fatalf("%d %d %v", tot, free, ok)
	}
	if tot, _, ok := parseSwap("SwapTotal: 0 kB\nSwapFree: 0 kB\n"); !ok || tot != 0 {
		t.Fatalf("no swap: %d %v", tot, ok)
	}
	if _, _, ok := parseSwap("garbage"); ok {
		t.Fatal("ok on garbage")
	}
}

func TestParseMeminfo(t *testing.T) {
	tot, av, ok := parseMeminfo("MemTotal:         435192 kB\nMemFree:          288544 kB\nMemAvailable:     318616 kB\n")
	if !ok || tot != 424 || av != 311 {
		t.Fatalf("%d %d %v", tot, av, ok)
	}
	if _, _, ok := parseMeminfo("garbage"); ok {
		t.Fatal("ok on garbage")
	}
}
