package main

import "testing"

func TestDakboardRelease(t *testing.T) {
	for in, want := range map[string]string{
		"0.1.0":     "0.01",
		"1.2.3":     "1.02",
		"1.10.0":    "1.10",
		"2.99.7":    "2.99",
		"10.0.1":    "10.00",
		"1.100.0":   "0.00",
		"0.0.0-dev": "0.00",
		"1.2.3-rc1": "0.00",
		"1.2":       "0.00",
		"v1.2.3":    "0.00",
		"":          "0.00",
	} {
		if got := dakboardRelease(in); got != want {
			t.Errorf("dakboardRelease(%q) = %q, want %q", in, got, want)
		}
	}
}
