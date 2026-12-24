// Package env holds process-wide settings and a small command runner.
package env

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Mock makes every platform package return simulated data instead of
// touching the system, so the panel can be developed on a normal PC.
var Mock bool

// DataDir is where runtime files (xray config, geo caches) are written.
var DataDir = "/var/run/toofanwrt"

// Run executes a command with a timeout and returns trimmed stdout.
func Run(timeout time.Duration, name string, args ...string) (string, error) {
	return RunInput(timeout, "", name, args...)
}

func RunInput(timeout time.Duration, stdin string, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	// A killed script can leave a child holding the pipes; without this,
	// Run waited for that child too, far past the timeout.
	cmd.WaitDelay = 2 * time.Second
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	err := cmd.Run()
	if err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return strings.TrimSpace(out.String()), fmt.Errorf("%s: %s", name, msg)
	}
	return strings.TrimSpace(out.String()), nil
}

// Ubus calls a ubus method and returns its JSON output.
func Ubus(path, method, args string) (string, error) {
	if args == "" {
		args = "{}"
	}
	return Run(10*time.Second, "ubus", "call", path, method, args)
}

var (
	tzMu      sync.Mutex
	tzOffset  int
	tzChecked time.Time
)

// TZOffsetMinutes is the router's own time zone (System settings), as
// minutes east of UTC. Go can't see it: OpenWrt keeps it in /etc/TZ, not in
// the zone files Go reads, so time.Now() is always UTC there.
func TZOffsetMinutes() int {
	if Mock {
		return 210 // Asia/Tehran
	}
	tzMu.Lock()
	defer tzMu.Unlock()
	if !tzChecked.IsZero() && time.Since(tzChecked) < time.Minute {
		return tzOffset
	}
	tzChecked = time.Now()
	if out, err := Run(3*time.Second, "date", "+%z"); err == nil {
		tzOffset = ParseTZ(out)
	}
	return tzOffset
}

// ParseTZ turns "+0330" / "-0500" into minutes.
func ParseTZ(z string) int {
	if len(z) != 5 || (z[0] != '+' && z[0] != '-') {
		return 0
	}
	h, err1 := strconv.Atoi(z[1:3])
	m, err2 := strconv.Atoi(z[3:5])
	if err1 != nil || err2 != nil {
		return 0
	}
	v := h*60 + m
	if z[0] == '-' {
		v = -v
	}
	return v
}

// Now is the time on the router's own clock face. Use it wherever a day or
// an hour matters (daily usage, night schedules, file names); with
// time.Now() a day in Iran started at 03:30.
func Now() time.Time {
	return time.Now().In(time.FixedZone("router", TZOffsetMinutes()*60))
}

func Logf(format string, a ...any) {
	log.Printf(format, a...)
}
