package api

import (
	"compress/gzip"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestStaticGzip(t *testing.T) {
	js := strings.Repeat("console.log('toofan');\n", 400)
	s := &Server{web: fstest.MapFS{
		"index.html":        {Data: []byte("<!doctype html><title>x</title>")},
		"assets/app.js":     {Data: []byte(js)},
		"assets/font.woff2": {Data: []byte("binary")},
	}}
	h := s.static()

	req := httptest.NewRequest("GET", "/assets/app.js", nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate, br")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("js not gzipped: %v", rec.Header())
	}
	if !strings.Contains(rec.Header().Get("Content-Type"), "javascript") {
		t.Fatalf("content type %q", rec.Header().Get("Content-Type"))
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(zr); string(b) != js {
		t.Fatal("body differs after gunzip")
	}

	// No gzip asked: plain file.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/assets/app.js", nil))
	if rec.Header().Get("Content-Encoding") != "" || rec.Body.String() != js {
		t.Fatal("plain request got an encoded body")
	}

	// Already-compressed formats are left alone.
	req = httptest.NewRequest("GET", "/assets/font.woff2", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "" {
		t.Fatal("woff2 must not be gzipped")
	}
}
