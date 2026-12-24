package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDamagedFileStillStarts(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(p, []byte(`{"lang":"en","proxy":{"ena`), 0o600)
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	if s.View().DNS.Provider != "isp" {
		t.Error("defaults expected")
	}
	if _, err := os.Stat(p + ".broken"); err != nil {
		t.Error("the damaged file was not kept")
	}
	if err := s.Update(func(c *Config) error { c.Lang = "en"; return nil }); err != nil {
		t.Fatal(err)
	}
	if s2, err := Open(p); err != nil || s2.View().Lang != "en" {
		t.Error("settings are not saved after a recovery")
	}
}
