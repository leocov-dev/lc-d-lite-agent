package display

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// MaxAutoWidth caps the automatic mode: a larger native mode (4K) falls back
// to the best mode up to this width. Users may still pick any mode.
const MaxAutoWidth = 1920

// Modes returns the DRM mode names of the first connected HDMI connector
// under sysDRM (normally /sys/class/drm), preferred mode first, duplicates
// removed. Nil if no HDMI display is connected.
func Modes(sysDRM string) []string {
	dirs, _ := filepath.Glob(filepath.Join(sysDRM, "card*-HDMI-A-*"))
	for _, d := range dirs {
		st, _ := os.ReadFile(filepath.Join(d, "status"))
		if strings.TrimSpace(string(st)) != "connected" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(d, "modes"))
		if err != nil {
			continue
		}
		var out []string
		seen := map[string]bool{}
		for _, m := range strings.Fields(string(b)) {
			if !seen[m] {
				seen[m] = true
				out = append(out, m)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

// ParseMode splits "1920x1080" or "1920x1080i".
func ParseMode(m string) (w, h int, interlaced bool, err error) {
	interlaced = strings.HasSuffix(m, "i")
	ws, hs, ok := strings.Cut(strings.TrimSuffix(m, "i"), "x")
	if !ok {
		return 0, 0, false, fmt.Errorf("mode %q", m)
	}
	if w, err = strconv.Atoi(ws); err != nil {
		return 0, 0, false, fmt.Errorf("mode %q", m)
	}
	if h, err = strconv.Atoi(hs); err != nil {
		return 0, 0, false, fmt.Errorf("mode %q", m)
	}
	return w, h, interlaced, nil
}

// AutoMode picks the automatic mode from modes (preferred first): the
// preferred mode if it is at most MaxAutoWidth wide, else the first
// progressive mode that is. "" means let the browser use the preferred mode.
func AutoMode(modes []string) string {
	if len(modes) == 0 {
		return ""
	}
	if w, _, _, err := ParseMode(modes[0]); err == nil && w <= MaxAutoWidth {
		return ""
	}
	for _, m := range modes[1:] {
		if w, _, i, err := ParseMode(m); err == nil && !i && w <= MaxAutoWidth {
			return m
		}
	}
	return ""
}

// ChooseMode resolves the configured mode: the user's choice if the display
// offers it, else AutoMode. "" means the browser's default (preferred).
func ChooseMode(configured string, modes []string) string {
	if configured != "" {
		for _, m := range modes {
			if m == configured {
				if m == modes[0] {
					return ""
				}
				return m
			}
		}
	}
	return AutoMode(modes)
}

// MemoryWarning returns a warning for modes larger than 1920x1080 on devices
// with under 1.5 GB of RAM, or "". The spike measured ~150 MB left at 1080p on
// a 512 MB Zero 2 W; GPU buffers grow with the pixel count. Never a block.
func MemoryWarning(mode string, memTotalMB int) string {
	w, h, _, err := ParseMode(mode)
	if err != nil || w*h <= 1920*1080 || memTotalMB <= 0 || memTotalMB >= 1536 {
		return ""
	}
	return fmt.Sprintf("%s has %.1fx the pixels of 1920x1080; with %d MB of RAM the display may run out of memory.",
		mode, float64(w*h)/(1920*1080), memTotalMB)
}
