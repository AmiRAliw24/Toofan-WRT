package api

import (
	"encoding/json"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"toofanwrt/internal/env"
)

// maxStreams caps open live streams: each one costs a goroutine and a
// snapshot every tick, and a router has little to spare.
const maxStreams = 8

var openStreams atomic.Int32

// streamEvery is how often the live stream sends a snapshot.
var streamEvery = 2 * time.Second

var (
	snapMu sync.Mutex
	snapAt time.Time
	snap   []byte
)

// overviewJSON is the snapshot every open stream sends, built once per tick
// however many tabs and phones are watching.
func (s *Server) overviewJSON() ([]byte, error) {
	snapMu.Lock()
	defer snapMu.Unlock()
	if snap != nil && time.Since(snapAt) < streamEvery/2 {
		return snap, nil
	}
	b, err := json.Marshal(s.overviewData())
	if err == nil {
		snap, snapAt = b, time.Now()
	}
	return b, err
}

// stream pushes the overview as Server-Sent Events, so open pages update
// the moment the router has new numbers instead of polling for them. The
// client falls back to polling when this is refused or cut.
func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusNotImplemented, "streaming unsupported")
		return
	}
	if openStreams.Add(1) > maxStreams {
		openStreams.Add(-1)
		writeErr(w, http.StatusServiceUnavailable, "too many live views")
		return
	}
	defer openStreams.Add(-1)

	c, _ := r.Cookie(cookieName)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	// Reconnect after 3s if the line drops.
	if _, err := w.Write([]byte("retry: 3000\n\n")); err != nil {
		return
	}

	t := time.NewTicker(streamEvery)
	defer t.Stop()
	idle := 0
	for {
		b, err := s.overviewJSON()
		if err == nil {
			if _, err := w.Write(append(append([]byte("event: overview\ndata: "), b...), '\n', '\n')); err != nil {
				return
			}
			fl.Flush()
		}
		select {
		case <-r.Context().Done():
			return
		case <-t.C:
		}
		// A logged-out session must not keep receiving data.
		if c == nil || !s.sess.valid(c.Value) {
			w.Write([]byte("event: auth\ndata: {}\n\n"))
			fl.Flush()
			return
		}
		env.MarkWatched()
		// Close after an hour; the browser reconnects at once. This bounds
		// any stream whose socket died without the kernel noticing.
		if idle++; idle > int(time.Hour/streamEvery) {
			return
		}
	}
}
