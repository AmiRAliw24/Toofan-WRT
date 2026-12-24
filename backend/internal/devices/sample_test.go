package devices

import "testing"

func TestSampleRestsWhenNobodyWatches(t *testing.T) {
	watched, idle := 0, 0
	for i := 0; i < 30; i++ { // one minute
		if sampleDue(i, true) {
			watched++
		}
		if sampleDue(i, false) {
			idle++
		}
	}
	if watched != 30 || idle != 6 {
		t.Fatalf("samples a minute: watched %d, idle %d", watched, idle)
	}
}
