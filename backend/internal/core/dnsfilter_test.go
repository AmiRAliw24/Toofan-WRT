package core

import (
	"reflect"
	"testing"
)

func TestDomesticOnly(t *testing.T) {
	iran := []string{"78.157.32.0/19", "5.200.0.0/16"}
	cases := []struct {
		in, iran, want []string
	}{
		// Mobinnet: the modem plus a Chinese public resolver.
		{[]string{"192.168.70.1", "114.114.114.114"}, iran, []string{"192.168.70.1"}},
		{[]string{"5.200.200.200", "8.8.8.8"}, iran, []string{"5.200.200.200"}},
		// Without the Iranian ranges only known foreign ones go.
		{[]string{"5.200.200.200", "8.8.8.8"}, nil, []string{"5.200.200.200"}},
		{[]string{"78.157.42.100", "10.202.10.10"}, nil, []string{"78.157.42.100", "10.202.10.10"}},
		// Nothing domestic: the list stays as it was.
		{[]string{"8.8.8.8", "1.1.1.1"}, iran, []string{"8.8.8.8", "1.1.1.1"}},
		{[]string{"fd00::1", "192.168.1.1"}, iran, []string{"192.168.1.1"}},
	}
	for _, c := range cases {
		if got := domesticOnly(c.in, c.iran); !reflect.DeepEqual(got, c.want) {
			t.Errorf("domesticOnly(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestISPDNSReportsIgnored(t *testing.T) {
	used := domesticOnly([]string{"192.168.70.1", "114.114.114.114"}, nil)
	if !reflect.DeepEqual(used, []string{"192.168.70.1"}) {
		t.Fatalf("used = %v", used)
	}
}
