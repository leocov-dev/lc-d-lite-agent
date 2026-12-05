// Package settings holds the device settings the management portal edits:
// orientation, video mode, timezone, the screen on/off schedule and the
// weekly update time. One JSON
// file, <Dir>/d-lite/settings.json, written atomically. No secrets.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"lcdcr/edge/agent/internal/atomicfile"
)

const file = "d-lite/settings.json"

// Schedule is one on/off pair, in the shape DAK OS keeps in its config:
// times are "H:MM" (24 h, local time); Days are 0 (Sunday) to 6, empty
// meaning every day.
type Schedule struct {
	Days    []int  `json:"days,omitempty"`
	OnTime  string `json:"on_time"`
	OffTime string `json:"off_time"`
}

// Settings is the whole file. The zero value is the default.
type Settings struct {
	// Orientation is the clockwise rotation of the picture in degrees:
	// 0, 90, 180 or 270. It must match the DAKboard screen's layout.
	Orientation int `json:"orientation"`
	// VideoMode is "" for automatic (native, capped at 1920 wide) or a DRM
	// mode name the display reports, e.g. "1920x1080" or "3840x2160".
	VideoMode string `json:"video_mode,omitempty"`
	// Timezone is an IANA name; "" keeps the system default.
	Timezone  string     `json:"timezone,omitempty"`
	Schedules []Schedule `json:"schedules,omitempty"`
	// Weekly system update (apt upgrade, two reboots). On by default.
	UpdatesOff bool `json:"updates_off,omitempty"`
	// UpdateDay is 0 (Sunday) to 6.
	UpdateDay int `json:"update_day,omitempty"`
	// UpdateTime is "HH:MM" local time; "" means DefaultUpdateTime.
	UpdateTime string `json:"update_time,omitempty"`
}

// DefaultUpdateTime is when the weekly update runs unless set.
const DefaultUpdateTime = "03:00"

// UpdateAt is the weekly update's day and "HH:MM" time.
func (s Settings) UpdateAt() (time.Weekday, string) {
	if s.UpdateTime == "" {
		return time.Weekday(s.UpdateDay), DefaultUpdateTime
	}
	return time.Weekday(s.UpdateDay), s.UpdateTime
}

var (
	modeRe = regexp.MustCompile(`^[1-9][0-9]{2,4}x[1-9][0-9]{2,4}i?$`)
	timeRe = regexp.MustCompile(`^([01]?[0-9]|2[0-3]):[0-5][0-9]$`)
)

// MaxSchedules bounds the schedule list.
const MaxSchedules = 14

// Validate reports the first problem, phrased for the portal user.
func (s Settings) Validate() error {
	switch s.Orientation {
	case 0, 90, 180, 270:
	default:
		return errors.New("orientation must be 0, 90, 180 or 270 degrees")
	}
	if s.VideoMode != "" && !modeRe.MatchString(s.VideoMode) {
		return fmt.Errorf("resolution %q is not a valid mode", s.VideoMode)
	}
	if s.Timezone != "" {
		if _, err := time.LoadLocation(s.Timezone); err != nil || s.Timezone == "Local" {
			return fmt.Errorf("unknown timezone %q", s.Timezone)
		}
	}
	if s.UpdateDay < 0 || s.UpdateDay > 6 {
		return errors.New("update day must be Sunday to Saturday")
	}
	if s.UpdateTime != "" && !timeRe.MatchString(s.UpdateTime) {
		return errors.New("update time must be HH:MM")
	}
	if len(s.Schedules) > MaxSchedules {
		return fmt.Errorf("at most %d schedules", MaxSchedules)
	}
	for i, sc := range s.Schedules {
		if !timeRe.MatchString(sc.OnTime) || !timeRe.MatchString(sc.OffTime) {
			return fmt.Errorf("schedule %d: times must be HH:MM", i+1)
		}
		if sc.OnTime == sc.OffTime {
			return fmt.Errorf("schedule %d: on and off times are the same", i+1)
		}
		seen := map[int]bool{}
		for _, d := range sc.Days {
			if d < 0 || d > 6 || seen[d] {
				return fmt.Errorf("schedule %d: bad day list", i+1)
			}
			seen[d] = true
		}
	}
	return nil
}

// Rotation is the Cog DRM "rotation" parameter: 90-degree steps
// counter-clockwise.
func (s Settings) Rotation() int { return ((360 - s.Orientation) % 360) / 90 }

// Store reads and writes the file under Dir (normally /data) and tells
// watchers about changes.
type Store struct {
	Dir string

	mu      sync.Mutex
	cur     *Settings
	changed chan struct{}
}

func (st *Store) path() string { return filepath.Join(st.Dir, file) }

// Get returns the current settings and a channel closed on the next change.
// A missing file gives the defaults. A corrupt or invalid file also gives
// the defaults, with the error, so the display still starts.
func (st *Store) Get() (Settings, <-chan struct{}, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.changed == nil {
		st.changed = make(chan struct{})
	}
	var err error
	if st.cur == nil {
		var s Settings
		s, err = st.load()
		st.cur = &s
	}
	return *st.cur, st.changed, err
}

func (st *Store) load() (Settings, error) {
	var s Settings
	b, err := os.ReadFile(st.path())
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return Settings{}, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return Settings{}, fmt.Errorf("settings: %w", err)
	}
	if err := s.Validate(); err != nil {
		return Settings{}, fmt.Errorf("settings: %w", err)
	}
	return s, nil
}

// Save validates and atomically replaces the file, then notifies watchers.
func (st *Store) Save(s Settings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(st.path()), 0o755); err != nil {
		return err
	}
	if err := atomicfile.WriteFile(st.path(), append(b, '\n'), 0o644); err != nil {
		return err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.changed == nil {
		st.changed = make(chan struct{})
	}
	c := s
	st.cur = &c
	close(st.changed)
	st.changed = make(chan struct{})
	return nil
}

// Reload rereads the file (another program, the setup portal, may have
// written it) and notifies watchers if it changed.
func (st *Store) Reload() error {
	s, err := st.load()
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.changed == nil {
		st.changed = make(chan struct{})
	}
	if err != nil {
		return err
	}
	if st.cur != nil && equal(*st.cur, s) {
		return nil
	}
	st.cur = &s
	close(st.changed)
	st.changed = make(chan struct{})
	return nil
}

func equal(a, b Settings) bool {
	if a.Orientation != b.Orientation || a.VideoMode != b.VideoMode || a.Timezone != b.Timezone || len(a.Schedules) != len(b.Schedules) ||
		a.UpdatesOff != b.UpdatesOff || a.UpdateDay != b.UpdateDay || a.UpdateTime != b.UpdateTime {
		return false
	}
	for i := range a.Schedules {
		x, y := a.Schedules[i], b.Schedules[i]
		if x.OnTime != y.OnTime || x.OffTime != y.OffTime || len(x.Days) != len(y.Days) {
			return false
		}
		for j := range x.Days {
			if x.Days[j] != y.Days[j] {
				return false
			}
		}
	}
	return true
}
