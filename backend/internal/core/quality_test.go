package core

import (
	"testing"
	"time"
)

func TestSettleLooksAgainBeforeAnOutage(t *testing.T) {
	run := func(starting bool, seq ...Sample) (Sample, int, time.Duration) {
		n := 0
		var slept time.Duration
		s := settle(func() Sample {
			v := seq[min(n, len(seq)-1)]
			n++
			return v
		}, func(d time.Duration) { slept += d }, starting)
		return s, n, slept
	}
	good, noDNS, dead := Sample{Dom: 40, Ext: 110}, Sample{Dom: -1, Ext: 110}, Sample{Dom: -1, Ext: -1}

	if _, n, slept := run(false, good); n != 1 || slept != 0 {
		t.Error("a good check must not be repeated")
	}
	if s, _, _ := run(true, dead, noDNS, good); s.Dom < 0 || s.Ext < 0 {
		t.Errorf("starting up was called an outage: %+v", s)
	}
	if s, _, _ := run(false, noDNS, Sample{Dom: 40, Ext: -1}); s.Dom != 40 || s.Ext != 110 {
		t.Errorf("each half counts once it answered: %+v", s)
	}
	// A real outage is still one, and is found within the minute.
	if s, _, slept := run(false, dead); s.Dom >= 0 || s.Ext >= 0 || slept > 30*time.Second {
		t.Errorf("a dead line: %+v after %v", s, slept)
	}
}
