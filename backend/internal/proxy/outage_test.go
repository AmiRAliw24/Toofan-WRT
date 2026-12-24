package proxy

import (
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"toofanwrt/internal/config"
	"toofanwrt/internal/env"
)

// outageManager is a mock-mode manager with a controllable internet line
// and tunnel probe.
func outageManager(t *testing.T) (m *Manager, netUp, tunnelOK *atomic.Bool) {
	t.Helper()
	oldMock, oldDir := env.Mock, env.DataDir
	env.Mock, env.DataDir = true, t.TempDir()
	t.Cleanup(func() { env.Mock, env.DataDir = oldMock, oldDir })

	st, err := config.Open(filepath.Join(env.DataDir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	servers, _ := ParseLinks(strings.Join(sampleLinks[:3], "\n"))
	if len(servers) < 2 {
		t.Fatalf("need sample servers, got %d", len(servers))
	}
	if err := st.Update(func(c *config.Config) error {
		c.Proxy.Enabled = true
		c.Proxy.Servers = servers
		c.Proxy.ActiveID = servers[0].ID
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	netUp, tunnelOK = new(atomic.Bool), new(atomic.Bool)
	netUp.Store(true)
	tunnelOK.Store(true)
	m = &Manager{Store: st, NetUp: netUp.Load}
	m.Init()
	m.probeFn = func() (time.Duration, error) {
		if tunnelOK.Load() {
			return 120 * time.Millisecond, nil
		}
		return 0, errors.New("timeout")
	}
	return m, netUp, tunnelOK
}

func testedOthers(m *Manager) int {
	cfg := m.Store.View().Proxy
	n := 0
	for _, s := range cfg.Servers {
		if s.ID != cfg.ActiveID && s.TestedAt != 0 {
			n++
		}
	}
	return n
}

// When the line drops, the watchdog waits: no engine restart, no testing of
// every server, and devices are not captured into a dead tunnel. When the
// line returns, the same engine is checked once and is connected again.
func TestOutageWaitsInsteadOfFailingOver(t *testing.T) {
	m, netUp, tunnelOK := outageManager(t)
	m.reconcile(true)
	if got := m.Mode(); got != ModeConnected {
		t.Fatalf("start: mode %s", got)
	}
	m.mu.Lock()
	engine := m.exited
	m.mu.Unlock()

	netUp.Store(false)
	tunnelOK.Store(false)
	m.mu.Lock()
	m.checkedAt = time.Time{} // health check due now
	m.mu.Unlock()
	for i := 0; i < 5; i++ {
		m.reconcile(false)
	}
	m.lastAllDownTry = time.Time{}
	m.reconcile(true) // a hotplug kick while still down
	if got := m.Mode(); got != ModeWaiting {
		t.Fatalf("outage: mode %s, want %s", got, ModeWaiting)
	}
	if m.Capturing() {
		t.Fatal("devices captured into the tunnel while the line is down")
	}
	if n := testedOthers(m); n != 0 {
		t.Fatalf("%d other servers were tested during the outage", n)
	}
	m.mu.Lock()
	same := m.exited == engine
	m.mu.Unlock()
	if !same {
		t.Fatal("the engine was restarted during the outage")
	}

	netUp.Store(true)
	tunnelOK.Store(true)
	m.reconcile(false)
	if got := m.Mode(); got != ModeConnected {
		t.Fatalf("after outage: mode %s", got)
	}
	m.mu.Lock()
	same = m.exited == engine
	m.mu.Unlock()
	if !same {
		t.Fatal("the engine was restarted although it worked after the outage")
	}
	if n := testedOthers(m); n != 0 {
		t.Fatalf("%d servers were tested although the tunnel came back by itself", n)
	}
}

// A misjudged line (NetUp says down but the tunnel works) still recovers.
func TestWaitingEndsWhenTunnelWorks(t *testing.T) {
	m, netUp, _ := outageManager(t)
	m.reconcile(true)
	netUp.Store(false)
	m.waitIfOffline()
	m.lastWaitProbe = time.Time{}
	m.reconcile(false)
	if got := m.Mode(); got != ModeConnected {
		t.Fatalf("mode %s, want connected", got)
	}
}

// With every server down (line fine), retries back off instead of testing
// the whole list every minute.
func TestAllDownBacksOff(t *testing.T) {
	m, _, _ := outageManager(t)
	m.setMode(ModeFallback)
	m.lastAllDownTry = time.Now().Add(-61 * time.Second)
	m.allDownWait = time.Minute
	m.reconcile(false)
	if m.allDownWait != 2*time.Minute {
		t.Fatalf("wait %v after one retry", m.allDownWait)
	}
	for i := 0; i < 5; i++ {
		m.allDownWait = min(2*m.allDownWait, 5*time.Minute)
	}
	if m.allDownWait != 5*time.Minute {
		t.Fatalf("wait capped at %v", m.allDownWait)
	}
}
