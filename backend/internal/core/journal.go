package core

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"sync"

	"toofanwrt/internal/env"
	"toofanwrt/internal/proxy"
)

// journal keeps the watchdogs' events on flash so they survive a reboot.
// After an outage the router was usually power-cycled, and with the events
// only in memory nothing was left to show what had gone wrong. Events are
// rare (a few a day), so the writes don't wear the flash.
type journal struct {
	mu   sync.Mutex
	path string
	max  int // bytes; the oldest half is dropped beyond this
}

func newJournal(path string) *journal { return &journal{path: path, max: 64 << 10} }

func (j *journal) Add(e proxy.Event) {
	if env.Mock {
		return
	}
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if st, err := os.Stat(j.path); err == nil && st.Size()+int64(len(b)) > int64(j.max) {
		j.trimLocked()
	}
	f, err := os.OpenFile(j.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	f.Write(append(b, '\n'))
	f.Close()
}

// trimLocked keeps the newer half of the file.
func (j *journal) trimLocked() {
	b, err := os.ReadFile(j.path)
	if err != nil {
		return
	}
	b = b[len(b)/2:]
	if i := bytes.IndexByte(b, '\n'); i >= 0 {
		b = b[i+1:]
	}
	os.WriteFile(j.path+".tmp", b, 0o600)
	os.Rename(j.path+".tmp", j.path)
}

// Recent returns up to n of the newest events, oldest first.
func (j *journal) Recent(n int) []proxy.Event {
	j.mu.Lock()
	defer j.mu.Unlock()
	f, err := os.Open(j.path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []proxy.Event
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e proxy.Event
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.Msg != "" {
			out = append(out, e)
		}
	}
	if len(out) > n {
		out = out[len(out)-n:]
	}
	return out
}

// Events is Recent without the system-log lines kept for diagnosis.
func (j *journal) Events(n int) []proxy.Event {
	var out []proxy.Event
	for _, e := range j.Recent(4 * n) {
		if e.Kind != "trace" {
			out = append(out, e)
		}
	}
	if len(out) > n {
		out = out[len(out)-n:]
	}
	return out
}
