package proxy

import (
	"net"
	"testing"
	"time"
)

// fakeDNS answers every query with the given rcode (or not at all, -1).
func fakeDNS(t *testing.T, rcode int) int {
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	go func() {
		buf := make([]byte, 1500)
		for {
			n, a, err := c.ReadFrom(buf)
			if err != nil {
				return
			}
			if rcode < 0 {
				continue
			}
			r := append([]byte{}, buf[:n]...)
			r[2] |= 0x80
			r[3] = byte(rcode)
			c.WriteTo(r, a)
		}
	}()
	return c.LocalAddr().(*net.UDPAddr).Port
}

func TestProbeDNS(t *testing.T) {
	for _, c := range []struct {
		rcode int
		ok    bool
	}{{0, true}, {3, true}, {2, false}, {-1, false}} {
		err := ProbeDNS(fakeDNS(t, c.rcode), 1500*time.Millisecond)
		if (err == nil) != c.ok {
			t.Errorf("rcode %d: %v", c.rcode, err)
		}
	}
}
