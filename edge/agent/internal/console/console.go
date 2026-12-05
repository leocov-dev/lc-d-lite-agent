// Package console keeps the text console in step with the display: it writes
// the message agetty shows above the login prompt (setup Wi-Fi name, link
// code, settings address) and rotates the console like the browser.
//
// The image links /etc/issue.d/d-lite.issue to IssuePath (in RAM: the root is
// read-only); after a change, `agetty --reload` makes waiting login prompts
// redraw. The link code ends up on the console on purpose (like the display
// page); it is never logged.
package console

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"lcdcr/edge/agent/internal/atomicfile"
	"lcdcr/edge/agent/internal/linker"
	"lcdcr/edge/agent/internal/settings"
)

// LinkSource is linker.Linker.
type LinkSource interface {
	State() (linker.State, <-chan struct{})
}

// SettingsSource is settings.Store.
type SettingsSource interface {
	Get() (settings.Settings, <-chan struct{}, error)
}

// Console updates the issue file and the console rotation.
type Console struct {
	Link     LinkSource
	Settings SettingsSource
	// Setup reports whether Wi-Fi setup is pending and the setup network name.
	Setup func() (pending bool, ssid string)
	// IssuePath is the file /etc/issue.d/d-lite.issue links to.
	IssuePath string
	// RotatePath is fbcon's rotate_all (/sys/class/graphics/fbcon/rotate_all);
	// empty leaves the rotation alone.
	RotatePath string
	// Reload redraws waiting login prompts (agetty --reload); nil does nothing.
	Reload func() error
	// Poll is how often to check the setup state, which has no change signal.
	Poll time.Duration
	Log  *slog.Logger
}

// Issue is the message above the login prompt, in agetty's issue format
// (\4 is the device's IPv4 address).
func Issue(setupPending bool, ssid string, l linker.State) string {
	var b strings.Builder
	b.WriteString("\nD-Lite\n")
	switch {
	case setupPending:
		fmt.Fprintf(&b, "Setup: on your phone, join the Wi-Fi network %s\n", escape(ssid))
		b.WriteString("and open http://10.42.0.1/ if the setup page does not open by itself.\n")
	case l.Phase == linker.PhaseLinking && l.Code != "":
		fmt.Fprintf(&b, "Link code: %s\n", escape(l.Code))
		b.WriteString("Enter it at dakboard.com: Displays & Devices, Add.\n")
		b.WriteString("Settings: http://\\4/\n")
	default:
		b.WriteString("Settings: http://\\4/\n")
	}
	b.WriteString("\n")
	return b.String()
}

// escape keeps agetty from reading a backslash as an escape.
func escape(s string) string { return strings.ReplaceAll(s, `\`, `\\`) }

// FBConRotation is fbcon's rotate value for an orientation: like the
// browser, the picture turns clockwise by the orientation (1 is 90°
// clockwise, 3 is 90° counterclockwise).
func FBConRotation(orientation int) int { return ((orientation%360 + 360) % 360) / 90 }

// Run updates the console until ctx ends.
func (c *Console) Run(ctx context.Context) {
	poll := time.NewTicker(c.Poll)
	defer poll.Stop()
	lastIssue, lastRot := "", -1
	for {
		l, linkCh := c.Link.State()
		st, setCh, _ := c.Settings.Get()
		pending, ssid := c.Setup()
		if issue := Issue(pending, ssid, l); issue != lastIssue {
			if err := atomicfile.WriteFile(c.IssuePath, []byte(issue), 0o644); err != nil {
				c.Log.Warn("console message not updated", "error", err)
			} else {
				lastIssue = issue
				if c.Reload != nil {
					if err := c.Reload(); err != nil {
						c.Log.Warn("redraw login prompts", "error", err)
					}
				}
			}
		}
		if rot := FBConRotation(st.Orientation); rot != lastRot && c.RotatePath != "" {
			if err := os.WriteFile(c.RotatePath, []byte(strconv.Itoa(rot)), 0o644); err != nil {
				c.Log.Warn("console rotation not set", "error", err)
			} else {
				lastRot = rot
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-linkCh:
		case <-setCh:
		case <-poll.C:
		}
	}
}
