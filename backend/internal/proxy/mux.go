package proxy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"toofanwrt/internal/config"
	"toofanwrt/internal/env"
)

/*
 * Mux: several connections share one tunnel connection.
 *
 * Without it every connection a device opens costs the router a complete
 * TLS handshake with the proxy server. Checking the server's certificate
 * (usually P-384) takes a 32-bit router CPU a few tenths of a second, so
 * eight new connections a second filled every core: a PC that switched its
 * own VPN off, and so reopened hundreds of connections at once, cut the
 * whole network off while a phone with its handful worked fine. Measured
 * against one server, eight streams per connection cost a ninth of the CPU.
 */
const (
	muxStreams    = 8
	muxUDPStreams = 16
	// muxRetry is how long a server that failed with Mux is started without
	// it (one bad moment must not disable it for good).
	muxRetry = 6 * time.Hour
	// muxProvenRetry is the same for a server that has worked with Mux before.
	muxProvenRetry = 10 * time.Minute
)

// canMux reports whether a server's protocol and transport can share
// connections through Mux.
func canMux(s config.Server) bool {
	ob, _, err := Outbound(s.Link)
	if err != nil {
		return false
	}
	switch ob.Protocol {
	case "vless", "vmess", "trojan":
	default:
		return false // other Shadowsocks servers don't know it; WireGuard needs none
	}
	if ob.StreamSettings != nil {
		switch strings.ToLower(ob.StreamSettings.Network) {
		case "", "raw", "tcp", "ws", "httpupgrade":
		default:
			return false // XHTTP, gRPC and mKCP share connections by themselves
		}
	}
	return !strings.Contains(s.Link, "flow=xtls-rprx-vision") // Vision forbids it
}

func addMux(ob *XOutbound) {
	// QUIC is refused in the firewall, or wanted when the user allowed it.
	ob.Mux = map[string]any{"enabled": true, "concurrency": muxStreams,
		"xudpConcurrency": muxUDPStreams, "xudpProxyUDP443": "allow"}
}

// useMux says whether to run a server with Mux now.
func (m *Manager) useMux(s config.Server) bool {
	m.mu.Lock()
	off := time.Now().Before(m.muxOff[s.ID])
	m.mu.Unlock()
	return !off && canMux(s)
}

// CheapConnections reports whether a new connection costs the router little
// with the running server: they share tunnel connections, or there is no
// TLS handshake. If not, the firewall lets a device open fewer per second.
func (m *Manager) CheapConnections() bool {
	m.mu.Lock()
	id, mux := m.activeID, m.runningMux
	m.mu.Unlock()
	s := findServer(m.Store.View().Proxy.Servers, id)
	if s == nil || mux {
		return true
	}
	switch strings.ToLower(s.Security) {
	case "tls", "reality":
	default:
		return true
	}
	switch strings.ToLower(s.Network) {
	case "", "raw", "tcp", "ws", "httpupgrade":
		return false
	}
	return true
}

// muxUntested reports whether the active server runs with Mux and has not
// yet answered through it.
func (m *Manager) muxUntested() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.runningMux && !m.muxOK[m.activeID]
}

// probeWithoutMux handles servers that don't understand Mux: if the tunnel
// answers without it, and again does not with it, the server stays that way
// for a while. Otherwise the fault is elsewhere and Mux stays on.
//
// The second look matters: right after a start the first probes can fail for
// any reason, and by the time Mux was off the line had come up. That one
// coincidence left a router doing a handshake per connection for hours, its
// CPU full and most connections failing.
func (m *Manager) probeWithoutMux(cfg config.Proxy) (time.Duration, bool) {
	m.mu.Lock()
	id := m.activeID
	m.mu.Unlock()
	try := func(mux bool) (time.Duration, bool) {
		m.mu.Lock()
		if m.muxOff == nil {
			m.muxOff = map[string]time.Time{}
		}
		if mux {
			delete(m.muxOff, id)
		} else {
			wait := muxRetry
			if m.muxProven[id] {
				wait = muxProvenRetry
			}
			m.muxOff[id] = time.Now().Add(wait)
		}
		m.mu.Unlock()
		if err := m.start(cfg, id, false); err != nil {
			return 0, false
		}
		d, err := m.probeRetry(2)
		return d, err == nil
	}
	if _, ok := try(false); ok {
		if d, ok := try(true); ok {
			m.muxAnswered(id)
			return d, true
		}
		if d, ok := try(false); ok {
			m.Note("info", "%s does not support Mux, running without it", serverName(cfg.Servers, id))
			return d, true
		}
	}
	m.mu.Lock()
	delete(m.muxOff, id)
	m.mu.Unlock()
	return 0, false
}

// muxAnswered records that a server answered through Mux. The proof is kept
// in a file, so it outlives a panel update.
func (m *Manager) muxAnswered(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.muxOK == nil {
		m.muxOK = map[string]bool{}
	}
	m.muxOK[id] = true
	if m.muxProven[id] {
		return
	}
	if m.muxProven == nil {
		m.muxProven = map[string]bool{}
	}
	m.muxProven[id] = true
	if b, err := json.Marshal(m.muxProven); err == nil {
		os.MkdirAll(env.DataDir, 0o700)
		os.WriteFile(muxProvenFile(), b, 0o600)
	}
}

func muxProvenFile() string { return filepath.Join(env.DataDir, "mux-ok.json") }

func (m *Manager) loadMuxProven() {
	if b, err := os.ReadFile(muxProvenFile()); err == nil {
		json.Unmarshal(b, &m.muxProven)
	}
}

// maybeMuxAgain gives Mux back to a server that is known to support it and
// lost it to a bad moment. Others are only asked again at the next start: for
// them every try is a short interruption for nothing.
func (m *Manager) maybeMuxAgain(cfg config.Proxy) {
	m.mu.Lock()
	id := m.activeID
	due := !m.runningMux && m.muxProven[id] && !m.muxOff[id].IsZero() && time.Now().After(m.muxOff[id])
	m.mu.Unlock()
	if due && m.start(cfg, id, false) == nil {
		m.CheckNow()
	}
}
