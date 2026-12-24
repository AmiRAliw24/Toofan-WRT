package env

import (
	"testing"
	"time"
)

func TestNowUsesTheRoutersClock(t *testing.T) {
	old := Mock
	Mock = true // Asia/Tehran
	defer func() { Mock = old }()
	n := Now()
	if _, off := n.Zone(); off != 210*60 {
		t.Errorf("offset %d", off)
	}
	if d := time.Since(n); d < -time.Second || d > time.Second {
		t.Errorf("not the same instant: %v", d)
	}
}
