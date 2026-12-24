//go:build !windows

package env

import (
	"os/exec"
	"syscall"
)

// Detach puts cmd in its own session, so it outlives the panel (which it
// may restart or stop).
func Detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// Sync flushes file system buffers to storage.
func Sync() { syscall.Sync() }

// DiskKB returns the total and available space of the file system holding
// path, in KiB (0, 0 when unknown).
func DiskKB(path string) (total, free int64) {
	var s syscall.Statfs_t
	if syscall.Statfs(path, &s) != nil {
		return 0, 0
	}
	bs := int64(s.Bsize)
	return int64(s.Blocks) * bs / 1024, int64(s.Bavail) * bs / 1024
}
