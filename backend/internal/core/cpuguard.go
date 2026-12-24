package core

import (
	"bufio"
	"bytes"

	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strconv"
	"strings"
	"time"

	"toofanwrt/internal/dnsctl"
	"toofanwrt/internal/env"
	"toofanwrt/internal/proxy"
)

/*
 * CPU guard. It acts when, for 30 s,
 *   - the whole router stays at 90% CPU or more, or
 *   - Xray alone fills every core it may use (it runs on all cores but
 *     one) while hardly any traffic flows: it is spinning, not working.
 * It then finds the process responsible and:
 *   - Xray: restarts the engine (a reconnect
 *     storm after an outage can leave it spinning); never while real
 *     traffic flows, so a big download is not cut;
 *   - dnsmasq: restarts it;
 *   - the panel itself: saves a goroutine dump for diagnosis;
 *   - anything else: notes its name in the events.
 * Restarts are rationed (3 in 20 minutes, then one per 10 minutes), so a
 * busy router is never stuck in a restart loop.
 */

const (
	guardEvery   = 5 * time.Second
	guardHotPct  = 90.0
	guardCoolPct = 75.0 // one dip below this ends a hot spell
	guardHotFor  = 6    // samples: 30 s
	// Below this WAN rate (bytes/s, both ways) a saturated Xray is not
	// moving real traffic.
	guardIdleWAN = 500e3
)

// cpuSample is one reading of the CPU counters.
type cpuSample struct {
	busy, total uint64            // /proc/stat, all cores
	engPID      int               // running Xray, 0 = none
	engTicks    uint64            // its utime + stime
	wanBps      float64           // WAN rx + tx right now
	procs       map[int]procTicks // per process, only read while hot
}

type procTicks struct {
	name  string
	ticks uint64 // utime + stime
}

type guardAction struct {
	kind    string  // "engine", "dnsmasq", "self", "other"
	culprit string  // process name
	share   float64 // the culprit's % of all CPU time over the hot spell
	busy    float64 // the router's CPU % over the hot spell
}

type cpuGuard struct {
	cores   int
	selfPID int
	now     func() time.Time

	prev     cpuSample
	hot      int
	start    cpuSample // per-process baseline of the hot spell
	wanSum   float64
	wanN     int
	restarts []time.Time
	lastAct  time.Time
}

// engineHot: Xray's share of all CPU time that means "every core it may
// use is full".
func (g *cpuGuard) engineHot() float64 {
	if g.cores > 1 {
		return 90 * float64(g.cores-1) / float64(g.cores)
	}
	return 90
}

func (g *cpuGuard) allowed(t time.Time) bool {
	if !g.lastAct.IsZero() && t.Sub(g.lastAct) < 2*time.Minute {
		return false
	}
	keep := g.restarts[:0]
	for _, r := range g.restarts {
		if t.Sub(r) < 20*time.Minute {
			keep = append(keep, r)
		}
	}
	g.restarts = keep
	if len(keep) < 3 {
		return true
	}
	return t.Sub(keep[len(keep)-1]) >= 10*time.Minute
}

// wantProcs says whether the next sample should include per-process ticks.
func (g *cpuGuard) wantProcs() bool { return g.hot > 0 }

func (g *cpuGuard) cool() {
	g.hot, g.start, g.wanSum, g.wanN = 0, cpuSample{}, 0, 0
}

// step takes a sample and returns an action once the router has been hot
// long enough.
func (g *cpuGuard) step(s cpuSample) *guardAction {
	defer func() { g.prev = s }()
	if g.prev.total == 0 || s.total <= g.prev.total {
		return nil
	}
	dt := float64(s.total - g.prev.total)
	pct := float64(s.busy-g.prev.busy) / dt * 100
	eng := 0.0
	if s.engPID != 0 && s.engPID == g.prev.engPID && s.engTicks >= g.prev.engTicks {
		eng = float64(s.engTicks-g.prev.engTicks) / dt * 100
	}
	engHot := eng >= g.engineHot()
	switch {
	case pct >= guardHotPct || engHot:
		g.hot++
	case pct < guardCoolPct && eng < g.engineHot()-15:
		g.cool()
		return nil
	default:
		if g.hot == 0 {
			return nil
		}
	}
	g.wanSum += s.wanBps
	g.wanN++
	if g.start.procs == nil {
		if s.procs != nil {
			g.start = s
		}
		return nil
	}
	if g.hot < guardHotFor || s.procs == nil {
		return nil
	}
	t := g.now()
	if !g.allowed(t) {
		return nil
	}
	span := float64(s.total - g.start.total)
	if span <= 0 {
		return nil
	}
	busy := float64(s.busy-g.start.busy) / span * 100
	wan := g.wanSum / float64(max(1, g.wanN))
	topPID, topTicks, topName := 0, uint64(0), ""
	for pid, p := range s.procs {
		b, ok := g.start.procs[pid]
		if !ok || p.ticks < b.ticks {
			continue
		}
		if d := p.ticks - b.ticks; d > topTicks {
			topPID, topTicks, topName = pid, d, p.name
		}
	}
	g.cool()
	g.lastAct = t
	if topPID == 0 {
		return nil
	}
	// Per-process ticks count one core's time; /proc/stat counts all cores.
	a := &guardAction{culprit: topName, share: float64(topTicks) / span * 100, busy: busy}
	switch {
	case topPID == s.engPID && s.engPID != 0:
		if wan >= guardIdleWAN {
			return nil // real traffic: the router is busy, not stuck
		}
		a.kind = "engine"
		g.restarts = append(g.restarts, t)
	case topPID == g.selfPID:
		a.kind = "self"
	case topName == "dnsmasq":
		a.kind = "dnsmasq"
		g.restarts = append(g.restarts, t)
	default:
		if busy < guardHotPct {
			return nil // only Xray may trigger below 90%
		}
		a.kind = "other"
	}
	return a
}

// cpuGuardLoop runs the guard; it is cheap: two small files per 5 s, and
// a /proc scan only while the router is hot.
func (c *Core) cpuGuardLoop() {
	if env.Mock {
		return
	}
	g := &cpuGuard{cores: runtime.NumCPU(), selfPID: os.Getpid(), now: time.Now}
	var ioPID int
	var ioPrev uint64
	var ioAt time.Time
	total, _ := proxy.MemInfo()
	tuneConntrack(total)
	mg := &memGuard{now: time.Now, ctCap: conntrackCap(total)}
	for {
		time.Sleep(guardEvery)
		s := cpuSample{}
		s.busy, s.total = readCPUTotals()
		if pid := c.Proxy.EnginePID(); pid != 0 {
			if p, ok := readPIDTicks(pid); ok {
				s.engPID, s.engTicks = pid, p.ticks
			}
		}
		w := c.Sampler.WAN()
		s.wanBps = w.RxBps + w.TxBps
		// Also what Xray itself moves: the WAN counter misses traffic on
		// links it doesn't watch (wwan, USB modem, aggregation), and a busy
		// Xray carrying real traffic must never look "stuck".
		if s.engPID != 0 {
			if n, ok := readPIDIO(s.engPID); ok {
				now := time.Now()
				if s.engPID == ioPID && n >= ioPrev {
					if sec := now.Sub(ioAt).Seconds(); sec > 0 {
						s.wanBps = max(s.wanBps, float64(n-ioPrev)/2/sec)
					}
				}
				ioPID, ioPrev, ioAt = s.engPID, n, now
			}
		}
		if g.wantProcs() {
			s.procs = readProcTicks()
		}
		if a := g.step(s); a != nil {
			c.cpuAct(a)
		}
		ms := memSample{ctCount: readUint(nfDir + "nf_conntrack_count"), ctMax: readUint(nfDir + "nf_conntrack_max")}
		ms.totalKiB, ms.availKiB = proxy.MemInfo()
		if s.engPID != 0 {
			ms.engRSSKiB = readRSS(s.engPID)
		}
		if a := mg.step(ms); a != nil {
			c.memAct(a)
		}
	}
}

func (c *Core) cpuAct(a *guardAction) {
	switch a.kind {
	case "engine":
		// A spinning Xray with no traffic is most often a dead line or
		// server: every app retries at once into the tunnel. A restart
		// can't help that; the tunnel check stops the capture (waiting or
		// fallback) or moves to another server.
		c.Proxy.CheckNow()
		if !c.netUp() {
			c.Proxy.Note("warn", "CPU guard: Xray used %.0f%% of the CPU for 30s with almost no traffic; the internet line is down, checking the tunnel", a.share)
			return
		}
		// A burst of new connections (a PC's own VPN switched off, every
		// app reconnecting at once) also looks like this for a while, and a
		// restart then cut them all and started the burst over. So the
		// first time only the tunnel is checked; Xray is restarted only if
		// it is still spinning when the guard fires again within 10 minutes.
		if time.Since(c.engineGuardAt) > 10*time.Minute {
			c.engineGuardAt = time.Now()
			c.Proxy.Note("warn", "CPU guard: Xray used %.0f%% of the CPU for 30s with little traffic; checking the tunnel", a.share)
			return
		}
		c.engineGuardAt = time.Time{}
		c.Proxy.Note("warn", "CPU guard: Xray still used %.0f%% of the CPU with almost no traffic; restarted it and checking the tunnel", a.share)
		go c.Proxy.Restart()
	case "dnsmasq":
		c.Proxy.Note("warn", "CPU guard: CPU at %.0f%% for 30s, mostly dnsmasq (%.0f%%); restarted it", a.busy, a.share)
		go dnsctl.Recover()
	case "self":
		path := filepath.Join(env.DataDir, "cpu-goroutines.txt")
		var buf bytes.Buffer
		if p := pprof.Lookup("goroutine"); p != nil {
			p.WriteTo(&buf, 1)
			os.WriteFile(path, buf.Bytes(), 0o600)
		}
		c.Proxy.Note("warn", "CPU guard: CPU at %.0f%% for 30s, mostly the panel (%.0f%%); saved %s for diagnosis", a.busy, a.share, path)
	default:
		c.Proxy.Note("warn", "CPU guard: CPU at %.0f%% for 30s, mostly %q (%.0f%%)", a.busy, a.culprit, a.share)
	}
}

// readPIDIO returns the bytes a process has read and written (rchar +
// wchar, sockets included).
func readPIDIO(pid int) (uint64, bool) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/io")
	if err != nil {
		return 0, false
	}
	var n uint64
	for _, l := range strings.Split(string(b), "\n") {
		for _, k := range []string{"rchar:", "wchar:"} {
			if v, ok := strings.CutPrefix(l, k); ok {
				x, _ := strconv.ParseUint(strings.TrimSpace(v), 10, 64)
				n += x
			}
		}
	}
	return n, true
}

func readPIDTicks(pid int) (procTicks, bool) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return procTicks{}, false
	}
	return parseProcStat(b)
}

// readCPUTotals returns busy and total jiffies of all cores.
func readCPUTotals() (busy, total uint64) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		return
	}
	fields := strings.Fields(sc.Text())
	if len(fields) < 5 || fields[0] != "cpu" {
		return
	}
	var idle uint64
	for i, v := range fields[1:] {
		n, _ := strconv.ParseUint(v, 10, 64)
		total += n
		if i == 3 || i == 4 { // idle + iowait
			idle += n
		}
	}
	return total - idle, total
}

// readProcTicks reads utime+stime of every process.
func readProcTicks() map[int]procTicks {
	ents, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	out := make(map[int]procTicks, len(ents))
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		if p, ok := parseProcStat(b); ok {
			out[pid] = p
		}
	}
	return out
}

// parseProcStat reads the name and utime+stime from /proc/<pid>/stat.
func parseProcStat(b []byte) (procTicks, bool) {
	s := string(b)
	l, r := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if l < 0 || r < l {
		return procTicks{}, false
	}
	f := strings.Fields(s[r+1:])
	// After the name: state(0) ppid ... utime is field 11, stime 12.
	if len(f) < 13 {
		return procTicks{}, false
	}
	ut, err1 := strconv.ParseUint(f[11], 10, 64)
	st, err2 := strconv.ParseUint(f[12], 10, 64)
	if err1 != nil || err2 != nil {
		return procTicks{}, false
	}
	return procTicks{name: s[l+1 : r], ticks: ut + st}, true
}
