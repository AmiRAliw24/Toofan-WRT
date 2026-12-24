package core

import (
	"testing"
	"time"
)

// feed simulates a 4-core router: every 5 s the router uses busyPct of all
// CPU, of which engPct is Xray (pid 100) and the rest "other" (pid 200).
type feed struct {
	busy, total, eng, other uint64
	wan                     float64
}

func (f *feed) next(g *cpuGuard, busyPct, engPct float64) *guardAction {
	const tick = 4 * 500 // 4 cores × 5 s × 100 Hz
	f.total += tick
	f.busy += uint64(busyPct / 100 * tick)
	f.eng += uint64(engPct / 100 * tick)
	f.other += uint64((busyPct - engPct) / 100 * tick)
	s := cpuSample{busy: f.busy, total: f.total, engPID: 100, engTicks: f.eng, wanBps: f.wan}
	if g.wantProcs() {
		s.procs = map[int]procTicks{100: {"xray", f.eng}, 200: {"other", f.other}, 1: {"procd", 5}}
	}
	return g.step(s)
}

func newGuard(t *time.Time) *cpuGuard {
	return &cpuGuard{cores: 4, selfPID: 300, now: func() time.Time { return *t }}
}

func TestGuardRestartsSpinningEngine(t *testing.T) {
	now := time.Now()
	g := newGuard(&now)
	f := &feed{wan: 20e3}
	var got *guardAction
	for i := 0; i < 12 && got == nil; i++ {
		now = now.Add(guardEvery)
		got = f.next(g, 80, 72) // Xray fills its 3 cores; router at 80%
	}
	if got == nil || got.kind != "engine" {
		t.Fatalf("want an engine restart, got %+v", got)
	}
	if got.share < 60 {
		t.Fatalf("share %.0f", got.share)
	}
}

func TestGuardLeavesRealTrafficAlone(t *testing.T) {
	now := time.Now()
	g := newGuard(&now)
	f := &feed{wan: 6e6} // a big download
	for i := 0; i < 20; i++ {
		now = now.Add(guardEvery)
		if a := f.next(g, 97, 72); a != nil {
			t.Fatalf("acted during real traffic: %+v", a)
		}
	}
}

func TestGuardIgnoresShortSpikes(t *testing.T) {
	now := time.Now()
	g := newGuard(&now)
	f := &feed{wan: 0}
	for i := 0; i < 40; i++ {
		now = now.Add(guardEvery)
		pct, eng := 98.0, 80.0
		if i%4 == 3 {
			pct, eng = 20, 5 // a calm moment every 20 s
		}
		if a := f.next(g, pct, eng); a != nil {
			t.Fatalf("acted on short spikes: %+v", a)
		}
	}
}

func TestGuardRationsRestarts(t *testing.T) {
	now := time.Now()
	g := newGuard(&now)
	f := &feed{}
	n := 0
	for i := 0; i < 12*20; i++ { // 20 minutes of a stuck engine
		now = now.Add(guardEvery)
		if a := f.next(g, 99, 74); a != nil {
			n++
		}
	}
	if n < 2 || n > 4 {
		t.Fatalf("%d restarts in 20 minutes", n)
	}
}

func TestGuardNamesOtherProcess(t *testing.T) {
	now := time.Now()
	g := newGuard(&now)
	f := &feed{}
	var got *guardAction
	for i := 0; i < 12 && got == nil; i++ {
		now = now.Add(guardEvery)
		got = f.next(g, 99, 5)
	}
	if got == nil || got.kind != "other" || got.culprit != "other" {
		t.Fatalf("got %+v", got)
	}
}

func TestParseProcStat(t *testing.T) {
	p, ok := parseProcStat([]byte("1234 (xray run) S 1 1234 1234 0 -1 4194560 100 0 0 0 750 250 0 0 25 5 9 0 100 0 0"))
	if !ok || p.name != "xray run" || p.ticks != 1000 {
		t.Fatalf("%+v %v", p, ok)
	}
}
