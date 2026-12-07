package display

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"lcdcr/edge/agent/internal/settings"
)

// Spec is one browser launch.
type Spec struct {
	Path string
	Args []string
	Env  []string
}

// Cog builds Cog launches. Values from the browser spike (.plan/d-lite.md):
// DRM/KMS with the GLES renderer, MSAA off (~10-15 MB less), and never
// WebKit GPU painting (WEBKIT_SKIA_ENABLE_CPU_RENDERING=0 hung the Pi).
type Cog struct {
	Bin        string // "cog"
	RuntimeDir string // tmpfs dir for profile, cache and runtime files
}

// Spec returns the launch of url for settings s on a display offering modes.
func (c Cog) Spec(url string, s settings.Settings, modes []string) Spec {
	params := fmt.Sprintf("renderer=gles,rotation=%d", s.Rotation())
	env := []string{
		"PATH=/usr/local/bin:/usr/bin:/bin",
		"LANG=C.UTF-8",
		"HOME=" + filepath.Join(c.RuntimeDir, "home"),
		"XDG_RUNTIME_DIR=" + filepath.Join(c.RuntimeDir, "run"),
		"XDG_CACHE_HOME=" + filepath.Join(c.RuntimeDir, "cache"),
		"XDG_DATA_HOME=" + filepath.Join(c.RuntimeDir, "data"),
		"XDG_CONFIG_HOME=" + filepath.Join(c.RuntimeDir, "config"),
		"WEBKIT_SKIA_MSAA_SAMPLE_COUNT=0",
	}
	if s.Timezone != "" {
		env = append(env, "TZ="+s.Timezone)
	}
	if m := ChooseMode(s.VideoMode, modes); m != "" {
		env = append(env, "COG_PLATFORM_DRM_VIDEO_MODE="+m)
	}
	return Spec{
		Path: c.Bin,
		// Page cache off: a display never navigates back.
		Args: []string{"--platform=drm", "-O", params, "--webprocess-failure=restart", "--enable-page-cache=false",
			"--bg-color=black", url},
		Env: env,
	}
}

// Proc is a running browser.
type Proc interface {
	Wait() error
	Stop(grace time.Duration) // TERM the process group, KILL after grace
}

// ExecLauncher starts specs as a real process group, optionally as another
// user, with a fresh RuntimeDir owned by that user.
type ExecLauncher struct {
	RuntimeDir string
	UID, GID   int // -1 keeps the agent's own
	Groups     []uint32
	// CacheMB > 0 mounts a tmpfs of that size on the cache dir
	// (XDG_CACHE_HOME): WebKit's disk cache would otherwise grow to its own
	// limit (100 MB with little free space), all of it in RAM. Needs root.
	CacheMB int
	// Warn reports a failed cache mount; the browser then starts without
	// the limit. Nil discards.
	Warn func(msg string, args ...any)
}

// Start prepares the runtime directory and starts the browser.
func (l ExecLauncher) Start(sp Spec) (Proc, error) {
	if l.RuntimeDir == "" || l.RuntimeDir == "/" {
		return nil, errors.New("display: no runtime dir")
	}
	cache := filepath.Join(l.RuntimeDir, "cache")
	unmountCache(cache)
	if err := os.RemoveAll(l.RuntimeDir); err != nil {
		return nil, err
	}
	for _, sub := range []string{"", "home", "run", "cache", "data", "config"} {
		p := filepath.Join(l.RuntimeDir, sub)
		if err := os.MkdirAll(p, 0o700); err != nil {
			return nil, err
		}
		if l.UID >= 0 {
			if err := os.Chown(p, l.UID, l.GID); err != nil {
				return nil, err
			}
		}
	}
	if l.CacheMB > 0 {
		if err := mountCache(cache, l.CacheMB, l.UID, l.GID); err != nil && l.Warn != nil {
			l.Warn("browser cache size limit not set", "error", err)
		}
	}
	cmd := exec.Command(sp.Path, sp.Args...)
	cmd.Env = sp.Env
	cmd.Dir = filepath.Join(l.RuntimeDir, "home")
	// Browser output includes the page URL: not passed to our log.
	cmd.Stdout, cmd.Stderr = nil, nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if l.UID >= 0 {
		cmd.SysProcAttr.Credential = &syscall.Credential{Uid: uint32(l.UID), Gid: uint32(l.GID), Groups: l.Groups}
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &execProc{cmd: cmd, done: make(chan struct{})}, nil
}

type execProc struct {
	cmd  *exec.Cmd
	done chan struct{}
	err  error
}

func (p *execProc) Wait() error {
	p.err = p.cmd.Wait()
	close(p.done)
	return p.err
}

func (p *execProc) Stop(grace time.Duration) {
	pgid := -p.cmd.Process.Pid
	syscall.Kill(pgid, syscall.SIGTERM)
	select {
	case <-p.done:
	case <-time.After(grace):
		syscall.Kill(pgid, syscall.SIGKILL)
	}
	// Stragglers in the group (WebKit helpers) after cog itself exited.
	syscall.Kill(pgid, syscall.SIGKILL)
}

// String renders a spec for logs without the URL.
func (sp Spec) String() string {
	return sp.Path + " (" + strconv.Itoa(len(sp.Args)) + " args)"
}
