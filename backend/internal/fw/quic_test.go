package fw

import (
	"strings"
	"testing"
)

// QUIC is marked before the TProxy rule and refused in forward; without
// BlockQUIC (or without TProxy) no QUIC rule exists.
func TestBlockQUIC(t *testing.T) {
	p := samplePlan()
	p.BlockQUIC = true
	s := Render(p)
	mark := strings.Index(s, "udp dport 443 meta mark set")
	tp := strings.Index(s, "tproxy ip to")
	if mark < 0 || tp < 0 || mark > tp {
		t.Fatalf("QUIC must be marked before the TProxy rule:\n%s", s)
	}
	if !strings.Contains(s, "chain quic_block") || !strings.Contains(s, "port-unreachable") {
		t.Fatalf("QUIC must be refused in forward:\n%s", s)
	}
	p.TProxy = false
	if strings.Contains(Render(p), "quic_block") {
		t.Fatal("no QUIC block while nothing is captured")
	}
	if strings.Contains(Render(samplePlan()), "udp dport 443") {
		t.Fatal("QUIC must pass when allowed")
	}
}
