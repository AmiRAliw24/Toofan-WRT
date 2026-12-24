package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"toofanwrt/internal/env"
)

const cookieName = "separ_session"

type sessions struct {
	mu       sync.Mutex
	tokens   map[string]time.Time   // by tokenKey, never the cookie itself
	file     string                 // "" = memory only
	failures map[string][]time.Time // per client IP
}

func newSessions() *sessions {
	return &sessions{tokens: map[string]time.Time{}, failures: map[string][]time.Time{}}
}

// openSessions keeps the sessions in a file, so updating the panel (which
// restarts it) doesn't log everybody out. The file lives in RAM, readable
// by root only, and holds hashes: neither a reboot nor a leaked copy
// leaves a usable session behind.
func openSessions(file string) *sessions {
	s := newSessions()
	s.file = file
	if b, err := os.ReadFile(file); err == nil {
		json.Unmarshal(b, &s.tokens)
	}
	now := time.Now()
	for k, exp := range s.tokens {
		if now.After(exp) {
			delete(s.tokens, k)
		}
	}
	if s.tokens == nil {
		s.tokens = map[string]time.Time{}
	}
	return s
}

func tokenKey(tok string) string {
	h := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(h[:])
}

// save writes the sessions out; the caller holds the lock.
func (s *sessions) save() {
	if s.file == "" {
		return
	}
	b, _ := json.Marshal(s.tokens)
	os.MkdirAll(filepath.Dir(s.file), 0o700)
	tmp := s.file + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil || os.Rename(tmp, s.file) != nil {
		// A stale file could bring a revoked session back.
		os.Remove(tmp)
		os.Remove(s.file)
	}
}

func (s *sessions) create() string {
	b := make([]byte, 24)
	rand.Read(b)
	tok := hex.EncodeToString(b)
	now := time.Now()
	s.mu.Lock()
	// Sessions that were never used again expire here; otherwise every
	// login would stay in memory until the panel restarts.
	for t, exp := range s.tokens {
		if now.After(exp) {
			delete(s.tokens, t)
		}
	}
	s.tokens[tokenKey(tok)] = now.Add(14 * 24 * time.Hour)
	s.save()
	s.mu.Unlock()
	return tok
}

func (s *sessions) valid(tok string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := tokenKey(tok)
	exp, ok := s.tokens[k]
	if !ok {
		return false
	}
	if time.Now().After(exp) {
		delete(s.tokens, k)
		return false
	}
	return true
}

func (s *sessions) revoke(tok string) {
	s.mu.Lock()
	delete(s.tokens, tokenKey(tok))
	s.save()
	s.mu.Unlock()
}

// revokeOthers ends every session except keep.
func (s *sessions) revokeOthers(keep string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := tokenKey(keep)
	for t := range s.tokens {
		if t != k {
			delete(s.tokens, t)
		}
	}
	s.save()
}

// throttled limits password guessing: 5 failures per 5 minutes per IP.
func (s *sessions) throttled(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	keep := s.failures[ip][:0]
	for _, t := range s.failures[ip] {
		if time.Since(t) < 5*time.Minute {
			keep = append(keep, t)
		}
	}
	if len(keep) == 0 {
		delete(s.failures, ip) // don't keep an entry for every address ever seen
	} else {
		s.failures[ip] = keep
	}
	return len(keep) >= 5
}

func (s *sessions) fail(ip string) {
	s.mu.Lock()
	s.failures[ip] = append(s.failures[ip], time.Now())
	s.mu.Unlock()
}

var shadowFile = "/etc/shadow"

// rootHash returns root's password field from /etc/shadow.
func rootHash() (string, bool) {
	b, err := os.ReadFile(shadowFile)
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Split(line, ":")
		if len(f) > 1 && f[0] == "root" {
			return f[1], true
		}
	}
	return "", false
}

// shadowCheck verifies pw against /etc/shadow itself; ok is false when the
// file or its hash format can't be used.
func shadowCheck(pw string) (match, ok bool) {
	h, found := rootHash()
	if !found {
		return false, false
	}
	if h == "" {
		return pw == "", true
	}
	return verifyCrypt(pw, h)
}

// checkPassword verifies the root password (the same one SSH uses): from
// /etc/shadow directly, or through rpcd for hash formats it doesn't know.
func checkPassword(pw string) bool {
	if env.Mock {
		return pw == "admin"
	}
	if match, ok := shadowCheck(pw); ok {
		return match
	}
	args, _ := json.Marshal(map[string]any{"username": "root", "password": pw, "timeout": 60})
	out, err := env.Ubus("session", "login", string(args))
	if err != nil {
		return false
	}
	var r struct {
		Session string `json:"ubus_rpc_session"`
	}
	if json.Unmarshal([]byte(out), &r) != nil || r.Session == "" {
		return false
	}
	env.Ubus("session", "destroy", `{"ubus_rpc_session":"`+r.Session+`"}`)
	return true
}

// rootHasNoPassword is true on a fresh or reset OpenWrt, where root logs in
// with an empty password until one is set.
func rootHasNoPassword() bool {
	if env.Mock {
		return false
	}
	h, ok := rootHash()
	return ok && h == ""
}

func clientIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	ip := clientIP(r)
	if s.sess.throttled(ip) {
		writeErr(w, http.StatusTooManyRequests, "too many attempts, wait a few minutes")
		return
	}
	if !checkPassword(in.Password) {
		s.sess.fail(ip)
		time.Sleep(700 * time.Millisecond)
		writeErr(w, http.StatusUnauthorized, "wrong password")
		return
	}
	tok := s.sess.create()
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: tok, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, MaxAge: 14 * 24 * 3600,
	})
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		s.sess.revoke(c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1})
	writeJSON(w, map[string]bool{"ok": true})
}

// requireAuth guards the API; mutating calls must also be JSON, which a
// cross-site form can't send without a CORS preflight.
func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(cookieName)
		if err != nil || !s.sess.valid(c.Value) {
			writeErr(w, http.StatusUnauthorized, "login required")
			return
		}
		env.MarkWatched()
		// Uploads send raw bytes; a custom header can't be added cross-site
		// without a CORS preflight, so it is as safe as the JSON rule.
		upload := r.Header.Get("X-ToofanWrt-Upload") == "1"
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !upload {
			if ct := r.Header.Get("Content-Type"); len(ct) < 16 || ct[:16] != "application/json" {
				writeErr(w, http.StatusUnsupportedMediaType, "json required")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
