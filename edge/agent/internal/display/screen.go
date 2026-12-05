package display

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"time"
)

// Screen turns the display on or off.
type Screen interface {
	Set(ctx context.Context, on bool) error
}

// Screens sets each screen in turn (off in order, on in reverse) and joins
// the errors.
type Screens []Screen

func (ss Screens) Set(ctx context.Context, on bool) error {
	var errs []error
	for i := range ss {
		x := ss[i]
		if on {
			x = ss[len(ss)-1-i]
		}
		if err := x.Set(ctx, on); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// FBBlank blanks the display through the fbdev emulation (DPMS off on the
// HDMI connector). It works only while no other program (the browser) holds
// the display. path is /sys/class/graphics/fb0/blank.
func FBBlank(path string) func(off bool) error {
	return func(off bool) error {
		v := "0"
		if off {
			v = "1"
		}
		return os.WriteFile(path, []byte(v), 0)
	}
}

// CEC switches the display with HDMI-CEC (cec-ctl from v4l-utils, kernel CEC
// API), like DAK OS does with cec-client. Best effort: many monitors and
// some displays (CEC disabled in their menu) do not answer, hence the DPMS
// blanking by the supervisor as well.
type CEC struct {
	Device string // /dev/cec0
	// Run runs a command; nil uses exec.
	Run func(ctx context.Context, name string, args ...string) error
}

func (c CEC) run(ctx context.Context, args ...string) error {
	if c.Run != nil {
		return c.Run(ctx, "cec-ctl", args...)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "cec-ctl", args...).Run()
}

func (c CEC) Set(ctx context.Context, on bool) error {
	// Claim a playback logical address (idempotent).
	if err := c.run(ctx, "-d", c.Device, "--playback"); err != nil {
		return err
	}
	if on {
		return c.run(ctx, "-d", c.Device, "--to", "0", "--image-view-on")
	}
	return c.run(ctx, "-d", c.Device, "--to", "0", "--standby")
}

// Scheduler applies the on/off schedule from settings.
type Scheduler struct {
	Settings SettingsSource
	Screen   Screen
	Log      *slog.Logger
	Interval time.Duration // 30 s
	Now      func() time.Time
}

func (s *Scheduler) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Run blocks until ctx ends. At start it only acts if the screen should be
// off; afterwards it acts on every change of the wanted state.
func (s *Scheduler) Run(ctx context.Context) error {
	tick := time.NewTicker(s.Interval)
	defer tick.Stop()
	var applied *bool
	for {
		st, ch, _ := s.Settings.Get()
		want := ScreenOn(s.now().In(location(st.Timezone)), st.Schedules)
		if (applied == nil && !want) || (applied != nil && *applied != want) {
			if err := s.Screen.Set(ctx, want); err != nil {
				s.Log.Warn("screen schedule: switching the display failed", "on", want, "error", err)
			} else {
				s.Log.Info("screen schedule", "on", want)
			}
			// Record it either way: retrying every tick would spam a display
			// without CEC. The next change of the wanted state tries again.
			w := want
			applied = &w
		} else if applied == nil {
			w := want
			applied = &w
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		case <-ch:
		}
	}
}
