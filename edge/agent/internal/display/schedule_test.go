package display

import (
	"testing"
	"time"

	"lcdcr/edge/agent/internal/settings"
)

func at(day time.Weekday, hm string) time.Time {
	// 2026-12-06 is a Sunday.
	base := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(day))
	m, _ := minutes(hm)
	return base.Add(time.Duration(m) * time.Minute)
}

func TestScreenOn(t *testing.T) {
	everyday := []settings.Schedule{{OnTime: "6:30", OffTime: "22:00"}}
	weekdays := []settings.Schedule{{Days: []int{1, 2, 3, 4, 5}, OnTime: "7:00", OffTime: "18:00"}}
	overnight := []settings.Schedule{{OnTime: "20:00", OffTime: "2:00"}}
	cases := []struct {
		name string
		s    []settings.Schedule
		t    time.Time
		want bool
	}{
		{"no schedule", nil, at(time.Monday, "3:00"), true},
		{"before on", everyday, at(time.Monday, "6:29"), false},
		{"at on", everyday, at(time.Monday, "6:30"), true},
		{"midday", everyday, at(time.Monday, "12:00"), true},
		{"at off", everyday, at(time.Monday, "22:00"), false},
		{"weekday on", weekdays, at(time.Wednesday, "9:00"), true},
		{"weekday evening", weekdays, at(time.Wednesday, "19:00"), false},
		{"saturday follows friday off", weekdays, at(time.Saturday, "12:00"), false},
		{"monday early follows friday off", weekdays, at(time.Monday, "6:00"), false},
		{"overnight late", overnight, at(time.Tuesday, "23:00"), true},
		{"overnight after midnight", overnight, at(time.Tuesday, "1:00"), true},
		{"overnight morning", overnight, at(time.Tuesday, "9:00"), false},
	}
	for _, c := range cases {
		if got := ScreenOn(c.t, c.s); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestNextChange(t *testing.T) {
	night := []settings.Schedule{{OnTime: "23:00", OffTime: "04:00"}}
	if c, ok := NextChange(at(time.Saturday, "18:28"), night); !ok || c.Weekday() != time.Saturday || c.Format("15:04") != "23:00" {
		t.Fatalf("off now: %v %v", c, ok)
	}
	if c, ok := NextChange(at(time.Saturday, "23:30"), night); !ok || c.Weekday() != time.Sunday || c.Format("15:04") != "04:00" {
		t.Fatalf("on now: %v %v", c, ok)
	}
	if _, ok := NextChange(at(time.Saturday, "12:00"), nil); ok {
		t.Fatal("no schedule should never change")
	}
}
