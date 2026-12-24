package proxy

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

// MemInfo reads /proc/meminfo in KiB (0 when unknown).
func MemInfo() (total, avail uint64) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fs := strings.Fields(sc.Text())
		if len(fs) < 2 {
			continue
		}
		n, _ := strconv.ParseUint(fs[1], 10, 64)
		switch fs[0] {
		case "MemTotal:":
			total = n
		case "MemAvailable:":
			avail = n
		}
	}
	return total, avail
}

// limitEngine keeps one core free for routing, DNS and the panel, so a
// spinning Xray after an outage can't freeze everything. cmd.Env must
// already be set. There is deliberately no GOMEMLIMIT: once Xray's real
// need (many connections under load) passed it on a small router, Go
// collected garbage non-stop, which pinned the CPU and stalled traffic.
func limitEngine(cmd *exec.Cmd) {
	if n := runtime.NumCPU(); n > 1 {
		cmd.Env = append(cmd.Env, fmt.Sprintf("GOMAXPROCS=%d", n-1))
	}
}
