package display

import (
	"strconv"
	"strings"
	"time"

	"lcdcr/edge/agent/internal/settings"
)

// ScreenOn reports whether the schedule wants the screen on at now (local
// time of now's location). Like DAK OS: the most recent on or off time at or
// before now, searching back through the week, decides; with no entries the
// screen is on.
func ScreenOn(now time.Time, scheds []settings.Schedule) bool {
	type entry struct {
		min int // minutes since midnight
		on  bool
	}
	var week [7][]entry
	for _, s := range scheds {
		on, okOn := minutes(s.OnTime)
		off, okOff := minutes(s.OffTime)
		if !okOn || !okOff {
			continue
		}
		days := s.Days
		if len(days) == 0 {
			days = []int{0, 1, 2, 3, 4, 5, 6}
		}
		for _, d := range days {
			if d < 0 || d > 6 {
				continue
			}
			week[d] = append(week[d], entry{on, true}, entry{off, false})
		}
	}
	today := int(now.Weekday())
	nowMin := now.Hour()*60 + now.Minute()
	// Today up to now, then earlier days back through a full week.
	for back := 0; back <= 7; back++ {
		d := (today - back + 7) % 7
		best, found := -1, false
		on := true
		for _, e := range week[d] {
			if back == 0 && e.min > nowMin {
				continue
			}
			// Latest entry wins; at the same minute "off" wins over "on".
			if e.min > best || (e.min == best && !e.on) {
				best, on, found = e.min, e.on, true
			}
		}
		if found {
			return on
		}
	}
	return true
}

// NextChange is the next minute after now at which ScreenOn changes, ok
// false if it never does (no schedule, or one that never turns off).
func NextChange(now time.Time, scheds []settings.Schedule) (time.Time, bool) {
	cur := ScreenOn(now, scheds)
	t := now.Truncate(time.Minute)
	for i := 1; i <= 7*24*60; i++ {
		t = t.Add(time.Minute)
		if ScreenOn(t, scheds) != cur {
			return t, true
		}
	}
	return time.Time{}, false
}

func minutes(hm string) (int, bool) {
	h, m, ok := strings.Cut(hm, ":")
	if !ok {
		return 0, false
	}
	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)
	if err1 != nil || err2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, false
	}
	return hh*60 + mm, true
}
