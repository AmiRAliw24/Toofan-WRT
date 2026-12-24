package core

import (
	"testing"
	"time"
)

const ram = 512 * 1024 // KiB

func TestMemGuardRestartsBloatedEngine(t *testing.T) {
	now := time.Now()
	g := &memGuard{now: func() time.Time { return now }}
	var got *memAction
	for i := 0; i < 5 && got == nil; i++ {
		now = now.Add(guardEvery)
		got = g.step(memSample{totalKiB: ram, availKiB: ram * 5 / 100, engRSSKiB: ram * 30 / 100})
	}
	if got == nil || got.kind != "engine" {
		t.Fatalf("want a restart, got %+v", got)
	}
	// Not again within the cooldown.
	for i := 0; i < 12; i++ {
		now = now.Add(guardEvery)
		if a := g.step(memSample{totalKiB: ram, availKiB: ram * 5 / 100, engRSSKiB: ram * 30 / 100}); a != nil {
			t.Fatalf("restarted again after %d samples", i)
		}
	}
}

func TestMemGuardLeavesSmallEngineAlone(t *testing.T) {
	now := time.Now()
	g := &memGuard{now: func() time.Time { return now }}
	for i := 0; i < 20; i++ {
		now = now.Add(guardEvery)
		// Memory is low, but something else uses it.
		if a := g.step(memSample{totalKiB: ram, availKiB: ram * 5 / 100, engRSSKiB: ram * 10 / 100}); a != nil {
			t.Fatalf("acted: %+v", a)
		}
		// A big Xray with memory to spare is fine.
		if a := g.step(memSample{totalKiB: ram, availKiB: ram * 40 / 100, engRSSKiB: ram * 45 / 100}); a != nil {
			t.Fatalf("acted on a healthy Xray: %+v", a)
		}
	}
}

func TestMemGuardRunaway(t *testing.T) {
	now := time.Now()
	g := &memGuard{now: func() time.Time { return now }}
	a := g.step(memSample{totalKiB: ram, availKiB: ram / 2, engRSSKiB: ram * 2 / 3})
	if a == nil || a.kind != "engine" {
		t.Fatalf("got %+v", a)
	}
}

func TestMemGuardGrowsConntrack(t *testing.T) {
	now := time.Now()
	g := &memGuard{now: func() time.Time { return now }, ctCap: conntrackCap(ram)}
	a := g.step(memSample{totalKiB: ram, availKiB: ram / 2, ctCount: 31000, ctMax: 32768})
	if a == nil || a.kind != "conntrack" || a.grow != 49152 {
		t.Fatalf("got %+v", a)
	}
	// At the cap it only notes, once per 10 minutes.
	now = now.Add(11 * time.Minute)
	a = g.step(memSample{totalKiB: ram, availKiB: ram / 2, ctCount: 130000, ctMax: 131072})
	if a == nil || a.grow != 0 {
		t.Fatalf("got %+v", a)
	}
	now = now.Add(time.Minute)
	if a = g.step(memSample{totalKiB: ram, availKiB: ram / 2, ctCount: 130000, ctMax: 131072}); a != nil {
		t.Fatalf("noted twice: %+v", a)
	}
}

func TestConntrackSizes(t *testing.T) {
	for _, c := range []struct{ kib, cap, start uint64 }{
		{64 * 1024, 16384, 16384},
		{256 * 1024, 65536, 32768},
		{512 * 1024, 131072, 65536},
		{4 << 20, 262144, 131072},
	} {
		if g, s := conntrackCap(c.kib), conntrackStart(c.kib); g != c.cap || s != c.start {
			t.Errorf("%d KiB: cap %d start %d", c.kib, g, s)
		}
	}
}
