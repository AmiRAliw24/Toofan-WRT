package core

import "testing"

func TestPingMs(t *testing.T) {
	out := "64 bytes from 192.168.70.1: seq=0 ttl=64 time=3.912 ms\n64 bytes from 192.168.70.1: seq=1 ttl=64 time=0.402 ms"
	if got := pingMs(out); got != 1 {
		t.Errorf("got %d", got)
	}
	if got := pingMs("no answer"); got != -1 {
		t.Errorf("got %d", got)
	}
}

func TestWorseKeepsFailures(t *testing.T) {
	if worse(-1, 100) != -1 || worse(100, -1) != -1 || worse(40, 90) != 90 {
		t.Error("a failed check must stay visible in the chart")
	}
}

func TestInCIDRs(t *testing.T) {
	a, b := []string{"5.120.0.0/14", "bad"}, []string{"10.0.0.0/8", "bad"}
	if !inCIDRs("5.122.1.1", a) || inCIDRs("8.8.8.8", a) || inCIDRs("5.122.1.1", b) || !inCIDRs("10.1.1.1", b) || inCIDRs("x", a) {
		t.Error("wrong match (or a stale parsed list)")
	}
}
