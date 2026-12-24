package proxy

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand"
	"net"
	"strings"
	"time"
)

// ProbeDNS checks that Xray's DNS inbound answers through the tunnel. The
// socks probe alone can pass while every device lookup hangs (a DoH
// resolver the server can't reach, a stuck resolver connection): the panel
// said "connected" and nothing opened. A random name is asked so the cache
// (serveStale) can't answer for a dead resolver; "no such name" is a valid
// answer, only silence or SERVFAIL is not.
func ProbeDNS(port int, timeout time.Duration) error {
	name := fmt.Sprintf("tw-%08x.google.com", rand.Uint32())
	q := dnsQuery(uint16(rand.Intn(1<<16)), name)
	c, err := net.Dial("udp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return err
	}
	defer c.Close()
	deadline := time.Now().Add(timeout)
	buf := make([]byte, 1500)
	for time.Now().Before(deadline) {
		if _, err := c.Write(q); err != nil {
			return err
		}
		// Resend now and then: the query or its answer may be lost.
		c.SetReadDeadline(minTime(deadline, time.Now().Add(2500*time.Millisecond)))
		for {
			n, err := c.Read(buf)
			if err != nil {
				var ne net.Error
				if errors.As(err, &ne) && ne.Timeout() {
					break
				}
				return err
			}
			if n < 12 || binary.BigEndian.Uint16(buf) != binary.BigEndian.Uint16(q) {
				continue
			}
			switch rc := buf[3] & 0x0f; rc {
			case 0, 3: // an answer, or "no such name"
				return nil
			default:
				return fmt.Errorf("DNS through the tunnel fails (rcode %d)", rc)
			}
		}
	}
	return errors.New("DNS through the tunnel does not answer")
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func dnsQuery(id uint16, name string) []byte {
	b := make([]byte, 12, 64)
	binary.BigEndian.PutUint16(b[0:], id)
	b[2] = 1                             // recursion desired
	binary.BigEndian.PutUint16(b[4:], 1) // one question
	for _, l := range strings.Split(strings.TrimSuffix(name, "."), ".") {
		b = append(b, byte(len(l)))
		b = append(b, l...)
	}
	return append(b, 0, 0, 1, 0, 1) // root, type A, class IN
}
