//go:build windows

package env

import "os/exec"

// Windows builds exist only to develop the panel in -mock mode.

func Detach(cmd *exec.Cmd) {}

func Sync() {}

func DiskKB(path string) (total, free int64) { return 0, 0 }
