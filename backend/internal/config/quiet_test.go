package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Bookkeeping updates stay in memory until Flush or the next Update, so the
// flash isn't rewritten after every health check.
func TestUpdateQuietIsDeferred(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.json")
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	s.Update(func(c *Config) error { c.Proxy.PreferredID = "a"; return nil })
	s.UpdateQuiet(func(c *Config) { c.Proxy.ActiveID = "quiet1" })
	if s.Get().Proxy.ActiveID != "quiet1" {
		t.Fatal("quiet change must be live at once")
	}
	if b, _ := os.ReadFile(p); strings.Contains(string(b), "quiet1") {
		t.Fatal("quiet change written immediately")
	}
	s.Flush()
	if b, _ := os.ReadFile(p); !strings.Contains(string(b), "quiet1") {
		t.Fatal("Flush did not save the quiet change")
	}
	s.UpdateQuiet(func(c *Config) { c.Proxy.ActiveID = "quiet2" })
	s.Update(func(c *Config) error { c.Proxy.PreferredID = "b"; return nil })
	if b, _ := os.ReadFile(p); !strings.Contains(string(b), "quiet2") {
		t.Fatal("a normal Update must also save pending quiet changes")
	}
}
