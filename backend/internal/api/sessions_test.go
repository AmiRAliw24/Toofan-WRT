package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRevokeOthersKeepsThisSession(t *testing.T) {
	s := newSessions()
	a, b := s.create(), s.create()
	s.revokeOthers(a)
	if !s.valid(a) || s.valid(b) {
		t.Error("only the current session should survive a password change")
	}
}

// Updating the panel restarts it; the login must survive that, a logout
// must stay a logout, and the file must not contain a usable cookie.
func TestSessionsSurviveRestart(t *testing.T) {
	file := filepath.Join(t.TempDir(), "run", "sessions.json")
	s := openSessions(file)
	a, b := s.create(), s.create()
	s.revoke(b)
	raw, err := os.ReadFile(file)
	if err != nil || strings.Contains(string(raw), a) {
		t.Fatalf("file: %v, holds the cookie: %v", err, strings.Contains(string(raw), a))
	}
	s = openSessions(file)
	if !s.valid(a) || s.valid(b) || s.valid(tokenKey(a)) {
		t.Fatal("wrong sessions after a restart")
	}
	os.WriteFile(file, []byte("null"), 0o600)
	if s = openSessions(file); s.valid(a) || s.create() == "" {
		t.Fatal("a damaged file must mean no sessions, not a crash")
	}
}
