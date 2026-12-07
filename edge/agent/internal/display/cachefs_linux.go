package display

import (
	"fmt"
	"syscall"
)

// mountCache mounts a tmpfs of mb MB on dir, owned by uid:gid (-1 keeps
// root), so the browser's disk cache has a hard size limit.
func mountCache(dir string, mb, uid, gid int) error {
	opts := fmt.Sprintf("size=%dm,mode=0700", mb)
	if uid >= 0 {
		opts += fmt.Sprintf(",uid=%d,gid=%d", uid, gid)
	}
	return syscall.Mount("tmpfs", dir, "tmpfs", syscall.MS_NOSUID|syscall.MS_NODEV|syscall.MS_NOEXEC, opts)
}

// unmountCache detaches a cache tmpfs left by the previous run, if any.
func unmountCache(dir string) {
	_ = syscall.Unmount(dir, syscall.MNT_DETACH)
}
