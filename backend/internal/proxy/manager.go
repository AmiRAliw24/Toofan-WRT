package proxy

import (
	"context"
	"crypto/sha1"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"toofanwrt/internal/config"
	"toofanwrt/internal/env"
	"toofanwrt/internal/geo"
)

// Modes reported to the UI and used to decide firewall/DNS state.
const (
	ModeOff        = "off"
	ModeConnecting = "connecting"
	ModeConnected  = "connected"
	ModeDegraded   = "degraded"   // tunnel failing, watchdog is recovering
	ModeFallback   = "fallback"   // all servers down, traffic goes direct
	ModeKillSwitch = "killswitch" // all servers down, traffic blocked
	ModeSafe       = "safe"       // engine keeps crashing, direct internet
	// ModeWaiting: the internet itself is down (cable, modem, ISP). Nothing
	// is restarted or tested until it is back: blaming the servers here
	// restarted Xray and re-tested every server each minute, which pinned
	// the router's CPU and then made reconnecting slow.
	ModeWaiting = "waiting"
)

type Event struct {
	At   int64  `json:"at"`
	Kind string `json:"kind"` // info | warn | error
	Msg  string `json:"msg"`
}

type Status struct {
	Enabled   bool           `json:"enabled"`
	Mode      string         `json:"mode"`
	ActiveID  string         `json:"activeId"`
	Server    *config.Server `json:"server,omitempty"`
	LatencyMs int            `json:"latencyMs"`
	CheckedAt int64          `json:"checkedAt"`
	Fails     int            `json:"fails"`
	LastError string         `json:"lastError,omitempty"`
	Since     int64          `json:"since"`
	Events    []Event        `json:"events"`
	Testing   bool           `json:"testing"`
	Pending   []string       `json:"pending"`
}

type Manager struct {
	Store   *config.Store
	XrayBin string
	// XrayCompatBin is an older Xray (26.3.27) kept for servers the main
	// engine refuses (NeedsCompatEngine); "" = none installed.
	XrayCompatBin string
	ISPDNS        func() []string
	OnModeChange  func()      // firewall + DNS follow the mode
	KernelIran    func() bool // Iranian IPs already bypass Xray in nftables
	// NetUp reports whether the internet works without the tunnel; nil
	// means always. It must not depend on DNS (that may point into Xray).
	NetUp func() bool
	// OnEvent also receives every event (kept on flash across reboots).
	// It runs with the manager's lock held: it must not call back in.
	OnEvent func(Event)

	tester Tester

	mu        sync.Mutex
	mode      string
	activeID  string
	latency   int
	checkedAt time.Time
	fails     int
	lastErr   string
	since     time.Time
	events    []Event
	testing   int
	pending   map[string]bool // servers whose test result is still due
	crashes   []time.Time

	proc        *exec.Cmd
	cancel      context.CancelFunc
	tail        *tailBuffer
	exited      chan struct{}
	runningFP   string
	runningBase string // fingerprint without the proxy outbound
	runningBin  string // which Xray binary is running
	ready       bool   // the running Xray has opened its ports
	ovpn        *ovpnProc

	lastPreferredTry time.Time
	lastAutoBest     time.Time
	lastSubUpdate    time.Time
	lastAllDownTry   time.Time
	checkNow         atomic.Bool
	recheckAt        time.Time     // a failed check is repeated once before acting
	allDownWait      time.Duration // grows while every server stays down
	lastWaitProbe    time.Time
	reconnectedID    string                        // server the watchdog last reconnected ...
	reconnectedAt    time.Time                     // ... and when: see flapWindow
	shaky            map[string]time.Time          // servers we failed over from, and until when to stay off them
	probeFn          func() (time.Duration, error) // tests replace the tunnel probe
	runningMux       bool
	muxOK            map[string]bool      // servers that answered through Mux
	muxProven        map[string]bool      // the same, from earlier runs too
	muxOff           map[string]time.Time // servers that only work without Mux, and until when
	kick             chan struct{}
	restart          chan restartReq
}

type restartReq struct {
	bin  string // new main binary, "" = keep
	done chan error
}

func (m *Manager) Init() {
	m.tester.XrayBin, m.tester.CompatBin = m.XrayBin, m.XrayCompatBin
	DirectResolvers = m.isp
	if v := DetectXrayVersion(m.XrayBin); v != "" {
		env.Logf("xray %s", v)
	}
	m.mode = ModeOff
	m.kick = make(chan struct{}, 1)
	m.restart = make(chan restartReq)
	m.pending = map[string]bool{}
	m.loadMuxProven()
}

func (m *Manager) Mode() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.mode
}

// Capturing reports whether LAN traffic should be sent into Xray.
// While connecting, traffic is only captured once Xray listens (or with the
// kill switch on): capturing earlier sent every device's connections into a
// closed port for the many seconds Xray needs to load, so the network looked
// dead, and the flood of retries then competed with the first tunnel check.
func (m *Manager) Capturing() bool {
	m.mu.Lock()
	mode, ready := m.mode, m.ready && m.procAlive()
	m.mu.Unlock()
	switch mode {
	case ModeConnected, ModeDegraded, ModeKillSwitch:
		return true
	case ModeConnecting:
		return ready || m.Store.View().Proxy.KillSwitch
	case ModeWaiting:
		// Nothing to leak to while the line is down; without the kill switch
		// devices go direct, so their retries don't pile up inside Xray.
		return m.Store.View().Proxy.KillSwitch
	}
	return false
}

// UseTunnelDNS reports whether dnsmasq should forward to Xray's DNS port.
// Not while connecting: Xray isn't answering yet, and resolving the proxy
// server's own name must keep working.
func (m *Manager) UseTunnelDNS() bool {
	switch m.Mode() {
	case ModeConnected, ModeDegraded:
		return true
	}
	return false
}

func (m *Manager) Status() Status {
	cfg := m.Store.View()
	m.mu.Lock()
	defer m.mu.Unlock()
	st := Status{
		Enabled: cfg.Proxy.Enabled, Mode: m.mode, ActiveID: m.activeID, LatencyMs: m.latency,
		Fails: m.fails, LastError: m.lastErr, Testing: m.testing > 0, Pending: []string{},
		Events: append(make([]Event, 0, len(m.events)), m.events...),
	}
	if !m.checkedAt.IsZero() {
		st.CheckedAt = m.checkedAt.Unix()
	}
	if !m.since.IsZero() {
		st.Since = m.since.Unix()
	}
	for _, s := range cfg.Proxy.Servers {
		if s.ID == m.activeID {
			s := s
			st.Server = &s
		}
		if m.pending[s.ID] {
			st.Pending = append(st.Pending, s.ID)
		}
	}
	return st
}

func (m *Manager) logEvent(kind, format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	env.Logf("proxy: %s", msg)
	e := Event{At: time.Now().Unix(), Kind: kind, Msg: msg}
	m.events = append(m.events, e)
	if m.OnEvent != nil {
		m.OnEvent(e)
	}
	if len(m.events) > 60 {
		m.events = m.events[len(m.events)-60:]
	}
}

// SeedEvents puts events from before the last restart in front of the
// list, so the panel still shows what happened before a reboot.
func (m *Manager) SeedEvents(old []Event) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = append(append([]Event{}, old...), m.events...)
	if len(m.events) > 60 {
		m.events = m.events[len(m.events)-60:]
	}
}

// Note adds an event from outside the watchdog (the CPU guard).
func (m *Manager) Note(kind, format string, a ...any) {
	m.mu.Lock()
	m.logEvent(kind, format, a...)
	m.mu.Unlock()
}

// EnginePID is the running Xray's process id, 0 when none runs.
func (m *Manager) EnginePID() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.proc == nil || m.proc.Process == nil || !m.procAlive() {
		return 0
	}
	return m.proc.Process.Pid
}

func (m *Manager) setMode(mode string) {
	m.mu.Lock()
	changed := m.mode != mode
	if changed {
		m.mode = mode
		m.since = time.Now()
	}
	m.mu.Unlock()
	if changed && m.OnModeChange != nil {
		m.OnModeChange()
	}
}

// Kick asks the watchdog to re-evaluate immediately (after config edits).
func (m *Manager) Kick() {
	select {
	case m.kick <- struct{}{}:
	default:
	}
}

// Run is the watchdog loop.
// It ticks every 5 s so a crashed engine comes back quickly; the tunnel
// probe runs on its own, configurable interval (healthDue).
func (m *Manager) Run() {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	m.reconcile(true)
	for {
		select {
		case <-t.C:
			m.reconcile(false)
		case <-m.kick:
			m.reconcile(true)
		case r := <-m.restart:
			if r.bin != "" {
				m.XrayBin = r.bin
			}
			r.done <- m.restartNow()
		}
	}
}

func (m *Manager) reconcile(configChanged bool) {
	cfg := m.Store.View().Proxy
	if !cfg.Enabled {
		m.stopProc()
		m.stopOpenVPN()
		m.mu.Lock()
		m.activeID, m.fails, m.lastErr = "", 0, ""
		m.mu.Unlock()
		m.setMode(ModeOff)
		return
	}
	if len(cfg.Servers) == 0 {
		m.stopProc()
		m.mu.Lock()
		m.lastErr = "no servers"
		m.mu.Unlock()
		m.setMode(m.downMode(cfg))
		return
	}

	m.maybeUpdateSubs(cfg)

	want := cfg.ActiveID
	if findServer(cfg.Servers, want) == nil {
		want = cfg.Servers[0].ID
		if p := findServer(cfg.Servers, cfg.PreferredID); p != nil {
			want = p.ID
		}
	}

	m.mu.Lock()
	running := m.procAlive()
	active := m.activeID
	mode, modeSince := m.mode, m.since
	m.mu.Unlock()

	if mode == ModeWaiting {
		if !m.internetBack(running) {
			return
		}
		m.mu.Lock()
		m.fails, m.lastErr = 0, ""
		m.allDownWait = 0
		m.logEvent("info", "internet is back, checking the tunnel")
		m.mu.Unlock()
		m.setMode(ModeConnecting)
		mode = ModeConnecting
		if running && active == want && !configChanged {
			// The engine kept running: one check is enough, no restart.
			m.healthCheck(cfg)
			return
		}
	}

	if mode == ModeSafe && !configChanged {
		if time.Since(modeSince) < 5*time.Minute {
			return
		}
		m.mu.Lock()
		m.crashes = nil
		m.mu.Unlock()
	}

	if mode == ModeFallback || mode == ModeKillSwitch {
		// Everything was down: retry the whole list, waiting longer each
		// time (1, 2, 4, then every 5 minutes) since each retry tests every
		// server.
		wait := m.allDownWait
		if wait <= 0 {
			wait = time.Minute
		}
		if !configChanged && time.Since(m.lastAllDownTry) < wait {
			return
		}
		m.lastAllDownTry = time.Now()
		if configChanged {
			m.allDownWait = time.Minute
		} else {
			m.allDownWait = min(2*wait, 5*time.Minute)
		}
		m.failover(cfg, "")
		return
	}

	started := false
	if configChanged || !running || active != want {
		started = true
		if !running && active != "" && !configChanged {
			if m.recordCrash() {
				m.stopProc()
				m.mu.Lock()
				m.logEvent("error", "engine crashed repeatedly, switching to safe mode")
				m.mu.Unlock()
				m.setMode(ModeSafe)
				return
			}
			m.mu.Lock()
			m.logEvent("warn", "engine stopped unexpectedly, restarting")
			m.mu.Unlock()
		}
		if mode == ModeOff || mode == ModeSafe {
			m.setMode(ModeConnecting)
		}
		if err := m.start(cfg, want, false); err != nil {
			m.mu.Lock()
			m.lastErr = err.Error()
			m.logEvent("error", "could not start %s: %v", serverName(cfg.Servers, want), err)
			m.mu.Unlock()
			if m.waitIfOffline() {
				return
			}
			m.failover(cfg, want)
			return
		}
	}

	// Right after a (re)start the tunnel is always checked once, so the mode
	// reaches Connected (and DNS moves into the tunnel) even with the
	// periodic check off.
	if started || m.healthDue(cfg) {
		m.healthCheck(cfg)
	}
}

func (m *Manager) healthDue(cfg config.Proxy) bool {
	if m.checkNow.Swap(false) {
		return true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.recheckAt.IsZero() && !time.Now().Before(m.recheckAt) {
		m.recheckAt = time.Time{}
		return true
	}
	if m.mode == ModeConnecting {
		return true
	}
	// Paused means no frequent checks while healthy, but never none: with
	// no checks at all a dropped line or server went unnoticed, the panel
	// kept saying "connected", and every app's retries into the dead
	// tunnel kept Xray at 75% CPU. A tunnel that already failed keeps
	// being checked so it can recover or fail over.
	if cfg.HealthPaused && m.mode != ModeDegraded {
		return time.Since(m.checkedAt) >= pausedCheckEvery
	}
	iv := time.Duration(cfg.HealthInterval) * time.Second
	if iv <= 0 {
		iv = config.DefaultHealthInterval * time.Second
	}
	return time.Since(m.checkedAt) >= iv-time.Second
}

// recheckAfter is how soon a failed health check is repeated.
const recheckAfter = 20 * time.Second

// pausedCheckEvery is how often a paused health check still runs.
const pausedCheckEvery = 2 * time.Minute

// flapWindow: a server that breaks again this soon after a reconnect is not
// fixed by reconnecting it once more. Every cycle used to cost a minute or
// more of dead internet while a working server sat unused.
const flapWindow = 10 * time.Minute

// shakyFor is how long the watchdog does not return by itself to a server
// it had to leave. One good test is no proof: the server that keeps
// dropping also answers tests in between.
const shakyFor = 30 * time.Minute

// isShaky reports whether the watchdog left this server recently.
func (m *Manager) isShaky(id string) bool {
	return time.Now().Before(m.shaky[id])
}

// CheckNow asks the watchdog to test the tunnel on its next tick (the CPU
// guard calls it when Xray spins without moving traffic).
func (m *Manager) CheckNow() { m.checkNow.Store(true) }

func (m *Manager) healthCheck(cfg config.Proxy) {
	m.mu.Lock()
	tries := 2 // one lost probe on a busy line is not a broken tunnel
	if m.mode == ModeConnecting {
		// A fresh tunnel's first requests are the slow ones (handshakes,
		// Xray still warming up on a small CPU). Failing here restarted Xray
		// and then tested every server, so connecting took minutes.
		tries = 3
	}
	m.mu.Unlock()
	untested := m.muxUntested()
	if untested {
		tries = 2 // what is left is tried without Mux
	}
	d, err := m.probeRetry(tries)
	if untested {
		if err == nil {
			m.muxAnswered(m.activeID)
		} else if m.online() {
			if d2, ok := m.probeWithoutMux(cfg); ok {
				d, err = d2, nil
			}
		}
	}
	m.mu.Lock()
	m.checkedAt = time.Now()
	m.recheckAt = time.Time{}
	if err == nil {
		m.latency = int(d.Milliseconds())
		recovered := m.fails > 0
		m.fails, m.lastErr = 0, ""
		if recovered {
			m.logEvent("info", "tunnel recovered (%d ms)", m.latency)
		}
		active := m.activeID
		m.mu.Unlock()
		m.Store.UpdateQuiet(func(c *config.Config) {
			for i := range c.Proxy.Servers {
				if c.Proxy.Servers[i].ID == active {
					c.Proxy.Servers[i].LatencyMs = int(d.Milliseconds())
					c.Proxy.Servers[i].TestedAt = time.Now().Unix()
					c.Proxy.Servers[i].TestError = ""
				}
			}
		})
		m.setMode(ModeConnected)
		m.maybeMuxAgain(cfg)
		m.maybeReturnToPreferred(cfg)
		m.maybeAutoBest(cfg)
		return
	}
	m.mu.Unlock()
	// A dead line is not a dead server: restarting Xray or testing every
	// server can't help, and doing it in a loop is what pinned the CPU.
	if m.waitIfOffline() {
		return
	}
	m.mu.Lock()
	m.fails++
	m.lastErr = err.Error()
	fails, active := m.fails, m.activeID
	if fails == 1 {
		// One failed check is not a broken tunnel: a burst of new
		// connections (a PC's own VPN switched off, every app reconnecting
		// at once) can delay the probe past its timeout. Restarting Xray
		// then cut every connection, the apps reconnected all over again
		// and the CPU stayed pinned. So nothing changes yet; the check is
		// repeated shortly and only a second failure acts.
		m.recheckAt = time.Now().Add(recheckAfter)
		m.logEvent("warn", "health check failed (1): %v; checking again in %d s", err, int(recheckAfter.Seconds()))
		m.mu.Unlock()
		return
	}
	m.latency = -1
	m.logEvent("warn", "health check failed (%d): %v", fails, err)
	m.mu.Unlock()
	m.setMode(ModeDegraded)

	others := len(cfg.Servers) > 1
	flapping := others && m.reconnectedID == active && time.Since(m.reconnectedAt) < flapWindow
	if fails == 2 && !flapping {
		// Still failing: reconnect the same server.
		m.reconnectedID, m.reconnectedAt = active, time.Now()
		if err := m.start(cfg, active, true); err == nil {
			if d, err := m.probeRetry(3); err == nil {
				m.mu.Lock()
				m.fails, m.latency, m.lastErr = 0, int(d.Milliseconds()), ""
				m.logEvent("info", "reconnected to %s", serverName(cfg.Servers, active))
				m.mu.Unlock()
				m.setMode(ModeConnected)
				return
			}
		}
		if !others {
			return
		}
		// The reconnect did not help: look for a working server now rather
		// than leaving the network dead until the next check.
	}
	if flapping {
		m.Note("warn", "%s keeps dropping, looking for another server", serverName(cfg.Servers, active))
	}
	m.failover(cfg, active)
}

// failover tests every server and switches to the fastest one that answers.
func (m *Manager) failover(cfg config.Proxy, exclude string) {
	if m.waitIfOffline() {
		return
	}
	results := m.TestAll()
	best := ""
	bestMs := 1 << 30
	for _, r := range results {
		if r.LatencyMs > 0 && r.ID != exclude && r.LatencyMs < bestMs {
			best, bestMs = r.ID, r.LatencyMs
		}
	}
	if best == "" && exclude != "" {
		for _, r := range results {
			if r.ID == exclude && r.LatencyMs > 0 {
				best, bestMs = r.ID, r.LatencyMs
			}
		}
	}
	if best == "" {
		m.stopProc()
		m.mu.Lock()
		m.logEvent("error", "no server is reachable")
		m.lastErr = "no server is reachable"
		m.mu.Unlock()
		m.lastAllDownTry = time.Now()
		m.setMode(m.downMode(cfg))
		return
	}
	if err := m.start(cfg, best, false); err != nil {
		m.mu.Lock()
		m.lastErr = err.Error()
		m.mu.Unlock()
		m.setMode(m.downMode(cfg))
		return
	}
	if exclude != "" && best != exclude {
		if m.shaky == nil {
			m.shaky = map[string]time.Time{}
		}
		m.shaky[exclude] = time.Now().Add(shakyFor)
	}
	m.Store.UpdateQuiet(func(c *config.Config) { c.Proxy.ActiveID = best })
	m.mu.Lock()
	m.fails, m.latency = 0, bestMs
	m.logEvent("info", "switched to %s (%d ms)", serverName(cfg.Servers, best), bestMs)
	m.mu.Unlock()
	m.setMode(ModeConnected)
	if m.muxUntested() {
		m.CheckNow() // the server test ran without Mux
	}
}

func (m *Manager) maybeReturnToPreferred(cfg config.Proxy) {
	m.mu.Lock()
	active := m.activeID
	m.mu.Unlock()
	if cfg.PreferredID == "" || cfg.PreferredID == active || findServer(cfg.Servers, cfg.PreferredID) == nil {
		return
	}
	if time.Since(m.lastPreferredTry) < 3*time.Minute || m.isShaky(cfg.PreferredID) {
		return
	}
	m.lastPreferredTry = time.Now()
	r := m.TestServers([]string{cfg.PreferredID})
	if len(r) == 1 && r[0].LatencyMs > 0 {
		if err := m.start(cfg, cfg.PreferredID, false); err == nil {
			m.Store.UpdateQuiet(func(c *config.Config) { c.Proxy.ActiveID = cfg.PreferredID })
			m.mu.Lock()
			m.logEvent("info", "back on preferred server %s", serverName(cfg.Servers, cfg.PreferredID))
			m.mu.Unlock()
			if m.muxUntested() {
				m.CheckNow()
			}
		}
	}
}

func (m *Manager) maybeAutoBest(cfg config.Proxy) {
	if !cfg.AutoBest || time.Since(m.lastAutoBest) < 15*time.Minute {
		return
	}
	m.lastAutoBest = time.Now()
	m.mu.Lock()
	active, cur := m.activeID, m.latency
	m.mu.Unlock()
	results := m.TestAll()
	for _, r := range results {
		if r.ID == active && r.LatencyMs > 0 {
			cur = r.LatencyMs
		}
	}
	sort.Slice(results, func(i, j int) bool { return results[i].LatencyMs < results[j].LatencyMs })
	for _, r := range results {
		if r.LatencyMs <= 0 || r.ID == active || m.isShaky(r.ID) {
			continue
		}
		// Only move for a clear win, not noise.
		if cur > 0 && float64(r.LatencyMs) < float64(cur)*0.7 && cur-r.LatencyMs > 60 {
			if err := m.start(cfg, r.ID, false); err == nil {
				m.Store.UpdateQuiet(func(c *config.Config) { c.Proxy.ActiveID = r.ID })
				m.mu.Lock()
				m.logEvent("info", "faster server %s (%d ms vs %d ms)", serverName(cfg.Servers, r.ID), r.LatencyMs, cur)
				m.mu.Unlock()
				if m.muxUntested() {
					m.CheckNow()
				}
			}
		}
		break
	}
}

func (m *Manager) maybeUpdateSubs(cfg config.Proxy) {
	m.mu.Lock()
	due := time.Since(m.lastSubUpdate) >= 6*time.Hour
	m.mu.Unlock()
	if !cfg.SubAutoUpdate || len(cfg.Subscriptions) == 0 || !due {
		return
	}
	go m.UpdateSubscriptions("")
}

// online asks NetUp (nil = assume the internet works).
func (m *Manager) online() bool {
	return m.NetUp == nil || m.NetUp()
}

// waitIfOffline switches to ModeWaiting when the internet itself is down
// and reports whether it did. The engine is left as it is: once the line
// is back, the same process usually works at once.
func (m *Manager) waitIfOffline() bool {
	if m.online() {
		return false
	}
	m.mu.Lock()
	if m.mode != ModeWaiting {
		m.logEvent("warn", "the internet connection is down; waiting for it to come back")
	}
	m.fails, m.latency, m.lastErr = 0, -1, "internet is down"
	m.lastWaitProbe = time.Now()
	m.mu.Unlock()
	m.setMode(ModeWaiting)
	return true
}

// internetBack reports whether waiting can end. NetUp is cheap (a few
// direct dials); in case it misjudges a working line, the tunnel itself
// is also tried now and then.
func (m *Manager) internetBack(running bool) bool {
	if m.online() {
		return true
	}
	if !running || time.Since(m.lastWaitProbe) < 30*time.Second {
		return false
	}
	m.lastWaitProbe = time.Now()
	_, err := m.probe()
	return err == nil
}

func (m *Manager) downMode(cfg config.Proxy) string {
	if cfg.KillSwitch {
		return ModeKillSwitch
	}
	return ModeFallback
}

func (m *Manager) recordCrash() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	keep := m.crashes[:0]
	for _, t := range m.crashes {
		if now.Sub(t) < 3*time.Minute {
			keep = append(keep, t)
		}
	}
	m.crashes = append(keep, now)
	return len(m.crashes) >= 4
}

// TestAll measures every configured server and stores the results.
func (m *Manager) TestAll() []TestResult {
	return m.TestServers(nil)
}

func (m *Manager) TestServers(ids []string) []TestResult {
	cfg := m.Store.View().Proxy
	var pending []string
	for _, s := range cfg.Servers {
		if (ids == nil || contains(ids, s.ID)) && !IsOpenVPN(s) {
			pending = append(pending, s.ID)
		}
	}
	m.mu.Lock()
	m.testing++
	if m.pending == nil {
		m.pending = map[string]bool{}
	}
	for _, id := range pending {
		m.pending[id] = true
	}
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.testing--
		for _, id := range pending {
			delete(m.pending, id)
		}
		m.mu.Unlock()
	}()
	// Each result is stored the moment it arrives so the panel can show it.
	return m.tester.Test(cfg.Servers, ids, m.isp(), func(r TestResult) {
		now := time.Now().Unix()
		m.Store.UpdateQuiet(func(c *config.Config) {
			for i := range c.Proxy.Servers {
				if c.Proxy.Servers[i].ID == r.ID {
					c.Proxy.Servers[i].LatencyMs = r.LatencyMs
					c.Proxy.Servers[i].TestError = r.Error
					c.Proxy.Servers[i].TestedAt = now
				}
			}
		})
		m.mu.Lock()
		delete(m.pending, r.ID)
		m.mu.Unlock()
	})
}

// StartTest runs TestServers in the background; results appear in the
// server list one by one. It reports false when the same servers are
// already being measured.
func (m *Manager) StartTest(ids []string) bool {
	m.mu.Lock()
	busy := len(m.pending) > 0 && m.testing > 0
	if busy && ids != nil {
		busy = false
		for _, id := range ids {
			if m.pending[id] {
				busy = true
			}
		}
	}
	if m.pending == nil {
		m.pending = map[string]bool{}
	}
	if !busy {
		// Mark them now so the panel's first poll already sees them pending.
		cfg := m.Store.View().Proxy
		for _, s := range cfg.Servers {
			if (ids == nil || contains(ids, s.ID)) && !IsOpenVPN(s) {
				m.pending[s.ID] = true
			}
		}
	}
	m.mu.Unlock()
	if busy {
		return false
	}
	go m.TestServers(ids)
	return true
}

func (m *Manager) isp() []string {
	if m.ISPDNS == nil {
		return nil
	}
	return m.ISPDNS()
}

func (m *Manager) probeRetry(tries int) (d time.Duration, err error) {
	for i := 0; i < tries; i++ {
		if i > 0 {
			time.Sleep(2 * time.Second)
		}
		if d, err = m.probe(); err == nil {
			return d, nil
		}
	}
	return 0, err
}

func (m *Manager) probe() (time.Duration, error) {
	if m.probeFn != nil {
		return m.probeFn()
	}
	if env.Mock {
		if !m.online() {
			return 0, errors.New("timeout") // a simulated outage
		}
		if rand.Intn(40) == 0 {
			return 0, errors.New("timeout")
		}
		return time.Duration(110+rand.Intn(90)) * time.Millisecond, nil
	}
	d, err := ProbeSocks(SocksPort, 10*time.Second)
	if err != nil || m.activeOpenVPN() {
		return d, err
	}
	if err := ProbeDNS(DNSPort, 6*time.Second); err != nil {
		return 0, err
	}
	return d, nil
}

// activeOpenVPN: OpenVPN servers don't use Xray's DNS inbound.
func (m *Manager) activeOpenVPN() bool {
	m.mu.Lock()
	id := m.activeID
	m.mu.Unlock()
	s := findServer(m.Store.View().Proxy.Servers, id)
	return s != nil && IsOpenVPN(*s)
}

// start (re)launches Xray for the given server.
func (m *Manager) start(cfg config.Proxy, id string, force bool) error {
	srv := findServer(cfg.Servers, id)
	if srv == nil {
		return errors.New("server not found")
	}
	if IsOpenVPN(*srv) {
		if err := m.startOpenVPN(srv.ID); err != nil {
			return err
		}
	} else {
		m.stopOpenVPN()
	}
	opts := m.lastOpts(*srv)
	data, baseFP, err := BuildConfig(opts)
	if err != nil {
		return err
	}
	bin := m.binFor(*srv)
	fp := fmt.Sprintf("%x", sha1.Sum(data))
	m.mu.Lock()
	alive := m.procAlive()
	sameBin := m.runningBin == bin
	same := !force && alive && sameBin && m.activeID == id && m.runningFP == fp
	swappable := !force && alive && sameBin && m.runningBase == baseFP
	sameServer := m.activeID == id
	muxChanged := m.runningMux != opts.Mux
	m.mu.Unlock()
	if same {
		return nil
	}
	// Only the server changed: swap it inside the running Xray (milliseconds)
	// instead of restarting it and reloading every rule file (seconds).
	if swappable {
		if err := m.swapOutbound(*srv, opts.Mux); err == nil {
			m.mu.Lock()
			m.runningFP, m.activeID, m.runningMux = fp, id, opts.Mux
			if !sameServer {
				m.logEvent("info", "switched live to %s", srv.Name)
			}
			m.mu.Unlock()
			if muxChanged && m.OnModeChange != nil {
				m.OnModeChange() // the firewall's connection limit follows
			}
			return nil
		} else {
			env.Logf("proxy: live swap failed (%v), restarting", err)
		}
	}
	m.stopProc()
	m.mu.Lock()
	m.runningFP, m.runningBase, m.activeID, m.runningBin, m.runningMux = fp, baseFP, id, bin, opts.Mux
	m.mu.Unlock()
	if env.Mock {
		m.mu.Lock()
		m.exited = make(chan struct{})
		m.mu.Unlock()
		return nil
	}
	os.MkdirAll(env.DataDir, 0o700)
	path := filepath.Join(env.DataDir, "xray.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, bin, "run", "-c", path)
	cmd.Env = append(os.Environ(), "XRAY_LOCATION_ASSET="+geo.AssetDir())
	limitEngine(cmd)
	tail := &tailBuffer{max: 16384}
	cmd.Stdout, cmd.Stderr = tail, tail
	if err := cmd.Start(); err != nil {
		cancel()
		return err
	}
	lowerPriority(cmd.Process.Pid)
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	m.mu.Lock()
	m.proc, m.cancel, m.tail, m.exited = cmd, cancel, tail, exited
	m.mu.Unlock()

	// Xray loads its rule files before opening ports; on a small router CPU
	// that can take many seconds.
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-exited:
			return fmt.Errorf("engine exited: %s", lastLine(tail.String()))
		default:
		}
		if c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", SocksPort), 200*time.Millisecond); err == nil {
			c.Close()
			m.mu.Lock()
			m.ready = true
			m.mu.Unlock()
			if m.OnModeChange != nil {
				m.OnModeChange()
			}
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	msg := lastLine(tail.String())
	m.stopProc()
	return fmt.Errorf("engine did not open its ports in 45s: %s", msg)
}

// swapOutbound replaces the "proxy" outbound of the running Xray via its API.
func (m *Manager) swapOutbound(srv config.Server, mux bool) error {
	if env.Mock {
		return nil
	}
	ob, err := ProxyOutbound(srv)
	if err != nil {
		return err
	}
	if mux {
		addMux(ob)
	}
	b, _ := json.Marshal(map[string]any{"outbounds": []any{ob}})
	path := filepath.Join(env.DataDir, "outbound.json")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return err
	}
	server := "--server=" + APIAddr
	m.mu.Lock()
	bin := m.runningBin
	m.mu.Unlock()
	env.Run(15*time.Second, bin, "api", "rmo", server, "proxy")
	if out, err := env.Run(15*time.Second, bin, "api", "ado", server, path); err != nil {
		return fmt.Errorf("%v %s", err, lastLine(out))
	}
	// Keep the on-disk config in sync for the next restart.
	if full, _, err := BuildConfig(m.lastOpts(srv)); err == nil {
		os.WriteFile(filepath.Join(env.DataDir, "xray.json"), full, 0o600)
	}
	return nil
}

func (m *Manager) lastOpts(srv config.Server) BuildOpts {
	cfg := m.Store.View()
	var hosts []string
	for _, s := range cfg.Proxy.Servers {
		hosts = append(hosts, s.Address)
	}
	return BuildOpts{Server: srv, IranMode: cfg.Proxy.IranMode, BlockAds: cfg.DNS.BlockAds, ISPDNS: m.isp(),
		SecureDNS: SecureDNSFor(cfg.DNS), IranDNS: DomesticDNSFor(cfg.DNS), HaveIran: geo.HasAsset("iran.dat"), HaveGeoIP: geo.HasAsset("geoip.dat"),
		GeoSite: geo.Downloaded(), BlockMalware: cfg.DNS.BlockMalware,
		KernelIran: m.KernelIran != nil && m.KernelIran(), AllHosts: hosts,
		NoQUIC: !cfg.Proxy.AllowQUIC, Mux: m.useMux(srv)}
}

func (m *Manager) procAlive() bool {
	if m.exited == nil {
		return false
	}
	select {
	case <-m.exited:
		return false
	default:
		return true
	}
}

func (m *Manager) stopProc() {
	m.mu.Lock()
	cancel, exited := m.cancel, m.exited
	m.proc, m.cancel, m.exited, m.ready = nil, nil, nil, false
	m.mu.Unlock()
	if cancel != nil {
		cancel()
		select {
		case <-exited:
		case <-time.After(3 * time.Second):
		}
	}
}

// Stop is called on shutdown.
func (m *Manager) Stop() {
	m.tester.Stop()
	m.stopProc()
	m.stopOpenVPN()
}

// Logs returns the recent engine output.
func (m *Manager) Logs() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := ""
	if m.tail != nil {
		out = m.tail.String()
	}
	if m.ovpn != nil && m.ovpn.tail != nil {
		out += "\n--- openvpn ---\n" + m.ovpn.tail.String()
	}
	return out
}

func findServer(list []config.Server, id string) *config.Server {
	for i := range list {
		if list[i].ID == id {
			return &list[i]
		}
	}
	return nil
}

func serverName(list []config.Server, id string) string {
	if s := findServer(list, id); s != nil {
		return s.Name
	}
	return id
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// binFor picks the Xray binary for a server: the main engine unless only
// the compat one accepts it.
func (m *Manager) binFor(s config.Server) string {
	if m.XrayCompatBin != "" && NeedsCompatEngine(s) && RefusesPlainVLESS(XrayVersion) {
		return m.XrayCompatBin
	}
	return m.XrayBin
}

// Restart reloads the engine from scratch (new Xray binary or geo files)
// and reports whether the current server came back up. It runs on the
// watchdog goroutine, like every other start.
func (m *Manager) Restart() error { return m.request("") }

func (m *Manager) request(bin string) error {
	done := make(chan error, 1)
	select {
	case m.restart <- restartReq{bin: bin, done: done}:
	case <-time.After(2 * time.Minute):
		return errors.New("engine busy")
	}
	return <-done
}

// EngineBin is the main Xray binary in use.
func (m *Manager) EngineBin() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.tester.XrayBin
}

func (m *Manager) restartNow() error {
	if v := DetectXrayVersion(m.XrayBin); v != "" {
		env.Logf("xray %s", v)
	}
	m.tester.Stop() // rebuilt with the new binary/files on the next test
	m.mu.Lock()
	m.tester.XrayBin = m.XrayBin
	m.mu.Unlock()
	cfg := m.Store.View().Proxy
	if !cfg.Enabled {
		return nil
	}
	m.mu.Lock()
	id := m.activeID
	m.mu.Unlock()
	if id == "" {
		id = cfg.ActiveID
	}
	if findServer(cfg.Servers, id) == nil {
		return nil
	}
	if err := m.start(cfg, id, true); err != nil {
		m.mu.Lock()
		m.logEvent("error", "engine did not start after the change: %v", err)
		m.mu.Unlock()
		return err
	}
	m.healthCheck(cfg)
	return nil
}

// SetEngine switches the main Xray binary (version change) and restarts.
func (m *Manager) SetEngine(bin string) error { return m.request(bin) }
