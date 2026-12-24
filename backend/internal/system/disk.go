package system

import "toofanwrt/internal/env"

func diskUsage(path string) (total, free int64) { return env.DiskKB(path) }
