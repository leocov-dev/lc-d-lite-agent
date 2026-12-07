//go:build !linux

package display

import "errors"

// Host builds (development on a Mac): no size-limited cache.
func mountCache(dir string, mb, uid, gid int) error {
	return errors.New("cache size limit needs Linux")
}

func unmountCache(dir string) {}
