package proxy

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"toofanwrt/internal/config"
)

// due makes the next reconcile run the health check, as after its interval.
func due(m *Manager) {
	m.mu.Lock()
	m.checkedAt, m.recheckAt = time.Time{}, time.Time{}
	m.mu.Unlock()
}

// flapManager's servers all answer the (simulated) server tests.
func flapManager(t *testing.T) (*Manager, *atomic.Bool, *atomic.Bool) {
	m, netUp, ok := outageManager(t)
	m.Store.Update(func(c *config.Config) error {
		n := 0
		for i := range c.Proxy.Servers {
			for {
				n++
				s := config.Server{ID: fmt.Sprintf("s%d", n)}
				if mockResults([]config.Server{s})[0].LatencyMs > 0 {
					c.Proxy.Servers[i].ID = s.ID
					break
				}
			}
		}
		c.Proxy.ActiveID = c.Proxy.Servers[0].ID
		return nil
	})
	return m, netUp, ok
}

// A server that drops again soon after a reconnect is left for another one
// instead of being reconnected again and again.
func TestFlappingServerIsLeft(t *testing.T) {
	m, _, ok := flapManager(t)
	m.reconcile(true)
	first := m.Store.View().Proxy.ActiveID

	// First breakdown: the reconnect helps (probes work again after it).
	ok.Store(false)
	due(m)
	m.reconcile(false) // (1) only noted
	if got := m.Mode(); got != ModeConnected {
		t.Fatalf("one failed check changed the mode to %s", got)
	}
	m.reconnectedID, m.reconnectedAt = first, time.Now().Add(-time.Minute)
	due(m)
	m.reconcile(false) // (2) broke again a minute after a reconnect
	now := m.Store.View().Proxy.ActiveID
	if now == first {
		t.Fatal("still on the server that keeps dropping")
	}
	if !m.isShaky(first) {
		t.Fatal("the dropped server is not marked")
	}

	// It must not go straight back because the server answers one test.
	ok.Store(true)
	cfg := m.Store.Get().Proxy
	cfg.PreferredID = first
	m.lastPreferredTry = time.Time{}
	m.maybeReturnToPreferred(cfg)
	if m.Store.View().Proxy.ActiveID != now {
		t.Fatal("returned at once to the server it just left")
	}
	m.shaky[first] = time.Now().Add(-time.Second)
	m.maybeReturnToPreferred(cfg)
	if m.Store.View().Proxy.ActiveID != first {
		t.Fatal("did not return to the preferred server after the wait")
	}
}

// When the reconnect itself fails, the next server is tried at once.
func TestFailedReconnectMovesOn(t *testing.T) {
	m, _, ok := flapManager(t)
	m.reconcile(true)
	first := m.Store.View().Proxy.ActiveID
	ok.Store(false)
	due(m)
	m.reconcile(false)
	due(m)
	m.reconcile(false)
	if m.Store.View().Proxy.ActiveID == first {
		t.Fatal("stayed on a dead server although others work")
	}
}

func TestShortKeepsLettersWhole(t *testing.T) {
	long := ""
	for i := 0; i < 60; i++ {
		long += "ش"
	}
	if r := []rune(short(long)); len(r) != 49 || r[47] != 'ش' {
		t.Fatalf("cut inside a letter: %q", string(r))
	}
}
