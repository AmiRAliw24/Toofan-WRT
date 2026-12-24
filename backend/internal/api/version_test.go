package api

import "testing"

func TestNewerVersion(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"2.5.0", "2.0.1", true},
		{"2.0.1", "2.5.0", false}, // never offer a downgrade as an update
		{"2.10.0", "2.9.9", true},
		{"2.5", "2.5.0", false},
		{"2.5.0", "2.5.0", false},
		{"2026.11.01-mock", "dev", true},
	} {
		if got := newerVersion(c.a, c.b); got != c.want {
			t.Errorf("newerVersion(%q, %q) = %v", c.a, c.b, got)
		}
	}
}
