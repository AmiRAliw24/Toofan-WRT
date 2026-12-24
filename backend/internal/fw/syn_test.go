package fw

import (
	"strings"
	"testing"
)

// One device reopening hundreds of connections must not use up everybody's.
func TestDeviceSynLimit(t *testing.T) {
	p := samplePlan()
	if strings.Contains(Render(p), "syn_src") {
		t.Fatal("limit present although not asked for")
	}
	p.DeviceSyn = 6
	s := Render(p)
	limit := strings.Index(s, "update @syn_src { ip saddr limit rate over 6/second burst 30 packets } drop")
	if limit < 0 || limit > strings.Index(s, "tproxy ip to") || !strings.Contains(s, "set syn_src {") {
		t.Fatalf("limit missing or after the capture rule:\n%s", s)
	}
	if limit < strings.Index(s, "ip daddr @iran4 return") {
		t.Fatal("direct Iranian traffic must not be limited")
	}
	p.TProxy = false
	if strings.Contains(Render(p), "syn_src") {
		t.Fatal("limit present with the proxy off")
	}
}

// A client dialling the capture port itself would loop inside Xray.
func TestCapturePortClosed(t *testing.T) {
	p := samplePlan()
	want := "fib daddr type local meta l4proto { tcp, udp } th dport 12345 drop"
	if !strings.Contains(Render(p), want) {
		t.Fatal("capture port reachable from the LAN")
	}
	p.TProxy = false
	if strings.Contains(Render(p), want) {
		t.Fatal("rule present with the proxy off")
	}
}

// Only captured packets skip the general SYN limit.
func TestTunnelInputException(t *testing.T) {
	want := `insert rule inet fw4 input meta mark 0x1 tcp flags & (fin | syn | rst | ack) == syn accept comment "` + tunnelRule + "\"\n"
	if got := tunnelInputScript(); got != want {
		t.Fatalf("got %q", got)
	}
	if !strings.Contains(Render(samplePlan()), "meta mark set 1 tproxy ip to") {
		t.Fatal("the capture chain no longer sets the mark the exception trusts")
	}
}
