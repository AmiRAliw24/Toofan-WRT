package core

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"time"

	"toofanwrt/internal/env"
)

/*
 * Memory and connection-table guard, checked with the CPU guard every 5 s.
 *
 * A router that "goes into a coma" after the tunnel drops is usually not
 * short of CPU but of memory or of conntrack slots: every device retries at
 * once, Xray holds thousands of dead connections, and the kernel either
 * thrashes (no swap) or drops every new connection, the PC's link to the
 * router included. So:
 *   - when free memory stays under 8% for 15 s and Xray is the big user,
 *     Xray is restarted. Only its own memory counts (RssAnon): the binary
 *     and the geo files it maps are shared file pages the kernel can drop,
 *     and counting them made a healthy Xray on a small router look bloated;
 *   - the conntrack table is sized for the RAM at start, its timeouts for
 *     half-open and closed connections are shortened, and when it is 85%
 *     full it is grown (up to a RAM-based cap) and the event is noted.
 * Restarts share the CPU guard's rationing.
 */

const (
	memLowPct     = 8.0  // MemAvailable under this % of RAM is "low"
	memLowFor     = 3    // samples: 15 s
	memEngHeavy   = 25.0 // % of RAM: Xray is the cause of low memory
	memEngRunaway = 60.0 // % of RAM: a leak, even with memory to spare
	ctFullPct     = 85.0
)

type memSample struct {
	totalKiB, availKiB uint64
	engRSSKiB          uint64
	ctCount, ctMax     uint64
}

type memAction struct {
	kind  string // "engine" or "conntrack"
	avail float64
	eng   float64
	ct    float64
	grow  uint64 // new conntrack max
}

type memGuard struct {
	low      int
	ctNoted  time.Time
	ctCap    uint64
	lastRest time.Time
	now      func() time.Time
}

func (g *memGuard) step(s memSample) *memAction {
	t := g.now()
	if s.ctMax > 0 && float64(s.ctCount)/float64(s.ctMax)*100 >= ctFullPct {
		a := &memAction{kind: "conntrack", ct: float64(s.ctCount) / float64(s.ctMax) * 100}
		if next := s.ctMax * 3 / 2; g.ctCap > s.ctMax {
			a.grow = min(next, g.ctCap)
		}
		if a.grow > 0 || t.Sub(g.ctNoted) > 10*time.Minute {
			g.ctNoted = t
			return a
		}
	}
	if s.totalKiB == 0 {
		return nil
	}
	avail := float64(s.availKiB) / float64(s.totalKiB) * 100
	eng := float64(s.engRSSKiB) / float64(s.totalKiB) * 100
	if avail < memLowPct {
		g.low++
	} else {
		g.low = 0
	}
	runaway := eng >= memEngRunaway
	if !runaway && !(g.low >= memLowFor && eng >= memEngHeavy) {
		return nil
	}
	if !g.lastRest.IsZero() && t.Sub(g.lastRest) < 3*time.Minute {
		return nil
	}
	g.lastRest, g.low = t, 0
	return &memAction{kind: "engine", avail: avail, eng: eng}
}

// conntrackCap is the largest table the guard grows to: 256 entries per
// MiB of RAM (an entry is ~300 bytes, so at most ~7% of RAM), 16384 to
// 262144.
func conntrackCap(totalKiB uint64) uint64 {
	return min(max(totalKiB/1024*256, 16384), 262144)
}

// conntrackStart is the table size set at start: half the cap.
func conntrackStart(totalKiB uint64) uint64 {
	return max(conntrackCap(totalKiB)/2, 16384)
}

const nfDir = "/proc/sys/net/netfilter/"

// conntrackTimeouts shortens how long dead and half-open connections hold
// a slot (kernel defaults: 60-180 s). Only ever lowered.
var conntrackTimeouts = map[string]uint64{
	"nf_conntrack_tcp_timeout_syn_sent":   30,
	"nf_conntrack_tcp_timeout_syn_recv":   30,
	"nf_conntrack_tcp_timeout_fin_wait":   30,
	"nf_conntrack_tcp_timeout_close_wait": 30,
	"nf_conntrack_tcp_timeout_last_ack":   30,
	"nf_conntrack_tcp_timeout_time_wait":  30,
	"nf_conntrack_udp_timeout":            30,
	"nf_conntrack_udp_timeout_stream":     60,
	"nf_conntrack_icmp_timeout":           15,
}

func readUint(path string) uint64 {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	n, _ := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	return n
}

func writeUint(path string, n uint64) {
	os.WriteFile(path, []byte(strconv.FormatUint(n, 10)), 0o644)
}

// tuneConntrack sizes the table for the RAM and shortens the timeouts.
func tuneConntrack(totalKiB uint64) {
	if want := conntrackStart(totalKiB); readUint(nfDir+"nf_conntrack_max") < want {
		writeUint(nfDir+"nf_conntrack_max", want)
	}
	for k, v := range conntrackTimeouts {
		if cur := readUint(nfDir + k); cur == 0 || cur > v {
			writeUint(nfDir+k, v)
		}
	}
	env.Logf("conntrack: max %d, short timeouts set", readUint(nfDir+"nf_conntrack_max"))
}

// readRSS returns a process's own resident memory (RssAnon) in KiB.
func readRSS(pid int) uint64 {
	f, err := os.Open("/proc/" + strconv.Itoa(pid) + "/status")
	if err != nil {
		return 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "RssAnon:"); ok {
			fs := strings.Fields(v)
			if len(fs) > 0 {
				n, _ := strconv.ParseUint(fs[0], 10, 64)
				return n
			}
		}
	}
	return 0
}

func (c *Core) memAct(a *memAction) {
	switch a.kind {
	case "engine":
		c.Proxy.Note("warn", "Memory guard: free memory %.0f%%, Xray using %.0f%% of RAM; restarted it", a.avail, a.eng)
		go c.Proxy.Restart()
	case "conntrack":
		if a.grow > 0 {
			writeUint(nfDir+"nf_conntrack_max", a.grow)
			c.Proxy.Note("warn", "Connection table %.0f%% full; raised its size to %d", a.ct, a.grow)
		} else {
			c.Proxy.Note("warn", "Connection table %.0f%% full (at its limit); a device may be opening connections in a loop", a.ct)
		}
	}
}
