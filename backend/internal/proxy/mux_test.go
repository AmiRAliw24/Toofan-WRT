package proxy

import (
	"errors"
	"strings"
	"testing"
	"time"

	"toofanwrt/internal/config"
)

const wsTLSLink = "vless://2b3c1f6e-8d1a-4c7e-9f00-123456789abc@example.com:2053?type=ws&security=tls&path=%2Fa&sni=example.com&fp=chrome#ws"

func TestCanMux(t *testing.T) {
	for link, want := range map[string]bool{
		wsTLSLink: true,
		strings.Replace(wsTLSLink, "type=ws", "type=xhttp", 1):                                               false,
		strings.Replace(wsTLSLink, "type=ws", "type=grpc", 1):                                                false,
		strings.Replace(wsTLSLink, "type=ws&security=tls", "type=tcp&security=tls&flow=xtls-rprx-vision", 1): false,
		"ss://YWVzLTI1Ni1nY206cGFzcw@1.2.3.4:8388#ss":                                                        false,
		"trojan://pw@example.com:443?type=ws&security=tls&sni=example.com#t":                                 true,
	} {
		if got := canMux(config.Server{Link: link}); got != want {
			t.Errorf("canMux(%s) = %v", link, got)
		}
	}
}

// muxManager runs one WS+TLS server; answers says when the tunnel works.
func muxManager(t *testing.T, answers func(mux bool) bool) *Manager {
	m, _, _ := outageManager(t)
	servers, _ := ParseLinks(wsTLSLink)
	if len(servers) != 1 {
		t.Fatal("link not parsed")
	}
	m.Store.Update(func(c *config.Config) error {
		c.Proxy.Servers, c.Proxy.ActiveID = servers, servers[0].ID
		return nil
	})
	m.probeFn = func() (time.Duration, error) {
		if answers(m.runningMux) {
			return 100 * time.Millisecond, nil
		}
		return 0, errors.New("timeout")
	}
	return m
}

func TestMuxIsUsedAndProven(t *testing.T) {
	m := muxManager(t, func(bool) bool { return true })
	m.reconcile(true)
	if m.Mode() != ModeConnected || !m.runningMux || m.muxUntested() || !m.CheapConnections() {
		t.Fatalf("mode %s mux %v untested %v", m.Mode(), m.runningMux, m.muxUntested())
	}
}

// A server that doesn't know Mux must connect without the user noticing.
func TestServerWithoutMuxFallsBack(t *testing.T) {
	m := muxManager(t, func(mux bool) bool { return !mux })
	m.reconcile(true)
	if m.Mode() != ModeConnected || m.runningMux || m.CheapConnections() {
		t.Fatalf("mode %s mux %v", m.Mode(), m.runningMux)
	}
	m.reconcile(true) // a settings change must not switch it back on
	if m.Mode() != ModeConnected || m.runningMux {
		t.Fatal("Mux came back on a server that doesn't support it")
	}
}

// A dead server says nothing about Mux.
func TestDeadServerKeepsMuxChoice(t *testing.T) {
	m := muxManager(t, func(bool) bool { return false })
	m.reconcile(true)
	if len(m.muxOff) != 0 {
		t.Fatal("Mux was disabled because of a dead server")
	}
}

func TestBuildConfigMux(t *testing.T) {
	servers, _ := ParseLinks(wsTLSLink)
	for _, mux := range []bool{true, false} {
		data, _, err := BuildConfig(BuildOpts{Server: servers[0], Mux: mux})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), `"xudpConcurrency"`) != mux {
			t.Errorf("mux %v not reflected in the config", mux)
		}
	}
}
