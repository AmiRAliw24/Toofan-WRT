package core

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"toofanwrt/internal/proxy"
)

func TestUplinkWatchSteps(t *testing.T) {
	var w uplinkWatch
	t0 := time.Unix(1_000_000, 0)
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	steps := []struct {
		at        time.Duration
		healthy   bool
		mayReboot bool
		want      uplinkAction
	}{
		{0, false, true, upNone}, // first bad tick only starts the clock
		{20 * time.Second, false, true, upNone},
		{30 * time.Second, false, true, upRenew},
		{60 * time.Second, false, true, upNone},
		{90 * time.Second, false, true, upRadio},
		{3 * time.Minute, false, true, upNone}, // 3 min after the radio restart not yet
		{90*time.Second + 3*time.Minute, false, true, upRadio},
		{10 * time.Minute, false, true, upNone}, // next wait is 6 min
		{90*time.Second + 9*time.Minute, false, true, upRadio},
		{90*time.Second + 20*time.Minute, false, true, upNone},   // next wait is 12 min
		{90*time.Second + 21*time.Minute, false, false, upRadio}, // no reboot allowed
		{90*time.Second + 44*time.Minute, false, true, upNone},   // next wait is 24 min
		{90*time.Second + 45*time.Minute, false, true, upReboot},
	}
	for i, s := range steps {
		if got := w.next(at(s.at), s.healthy, s.mayReboot); got != s.want {
			t.Fatalf("step %d (%v): got %v, want %v", i, s.at, got, s.want)
		}
	}
	if got := w.next(at(50*time.Minute), true, true); got != upNone || !w.badSince.IsZero() || w.acts != 0 {
		t.Fatalf("a healthy tick must reset the watch: %+v", w)
	}
}

func TestUplinkWatchFlapResets(t *testing.T) {
	var w uplinkWatch
	t0 := time.Unix(1_000_000, 0)
	w.next(t0, false, true)
	w.next(t0.Add(25*time.Second), true, true) // a short drop heals itself
	if got := w.next(t0.Add(40*time.Second), false, true); got != upNone {
		t.Fatalf("a new drop must start its own clock, got %v", got)
	}
}

func TestIncidentSurvivesClockJump(t *testing.T) {
	in := NewIncidents(filepath.Join(t.TempDir(), "inc.json"))
	in.Observe("line", false)
	// The clock is set hours ahead (NTP after boot) while the outage lasts
	// only moments: the stored start moves with it.
	in.mu.Lock()
	idx := in.open["line"]
	in.list[idx].Start -= 7200
	in.mu.Unlock()
	in.Observe("line", true)
	got := in.List()[0]
	if d := got.End - got.Start; d < 0 || d > 5 {
		t.Fatalf("outage length %d s, want ~0", d)
	}
}

func TestJournalKeepsEventsAcrossRestarts(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	p := filepath.Join(t.TempDir(), "j.jsonl")
	j := newJournal(p)
	j.max = 400
	for i := 0; i < 30; i++ {
		j.Add(proxy.Event{At: int64(i), Kind: "warn", Msg: "drop"})
	}
	j.Add(proxy.Event{At: 99, Kind: "trace", Msg: "wpa_supplicant: CTRL-EVENT-DISCONNECTED"})
	if st, _ := os.Stat(p); st.Size() > 500 {
		t.Fatalf("journal grew to %d bytes", st.Size())
	}
	again := newJournal(p)
	ev := again.Events(5)
	if len(ev) != 5 || ev[4].At != 29 {
		t.Fatalf("events = %+v", ev)
	}
	if all := again.Recent(100); all[len(all)-1].Kind != "trace" {
		t.Fatalf("trace line missing: %+v", all)
	}
}
