package fw

import (
	"strings"
	"testing"
)

func TestParseCounters(t *testing.T) {
	out := `table inet toofanwrt {
	chain acct_up {
		type filter hook prerouting priority mangle - 20; policy accept;
		ip saddr 192.168.1.5 ip daddr != @private4 counter packets 3 bytes 180 comment "u 192.168.1.5"
		ip saddr 192.168.1.9 ip daddr != @private4 counter packets 0 bytes 0 comment "u 192.168.1.9"
	}
}
table inet toofanwrt {
	chain acct_down {
		type filter hook postrouting priority mangle; policy accept;
		ip daddr 192.168.1.5 ip saddr != @private4 limit rate over 125 kbytes/second burst 125 kbytes drop
		ip daddr 192.168.1.5 ip saddr != @private4 counter packets 12 bytes 98765 comment "d 192.168.1.5"
	}
}`
	up, down := map[string]uint64{}, map[string]uint64{}
	parseCounters(out, up, down)
	if up["192.168.1.5"] != 180 || up["192.168.1.9"] != 0 || len(up) != 2 {
		t.Fatalf("up = %v", up)
	}
	if down["192.168.1.5"] != 98765 || len(down) != 1 {
		t.Fatalf("down = %v", down)
	}
}

// A device joining must not reload the whole table (and its big Iranian
// set): only the accounting chains are swapped.
func TestAcctUpdateTouchesOnlyAccounting(t *testing.T) {
	s := renderAcctUpdate([]DeviceRule{{IP: "192.168.1.7", DownKbps: 800}})
	for _, want := range []string{"flush chain inet toofanwrt acct_up", "flush chain inet toofanwrt acct_down", `comment "u 192.168.1.7"`, `comment "d 192.168.1.7"`, "limit rate over 100 kbytes/second"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
	for _, bad := range []string{"iran4", "delete table", "chain proxy"} {
		if strings.Contains(s, bad) {
			t.Errorf("accounting update contains %q", bad)
		}
	}
	// The full render still carries the same accounting chains.
	full := Render(Plan{LANIfaces: []string{"br-lan"}, Devices: []DeviceRule{{IP: "192.168.1.7", DownKbps: 800}}})
	if !strings.Contains(full, renderAcct([]DeviceRule{{IP: "192.168.1.7", DownKbps: 800}})) {
		t.Fatal("Render and renderAcct disagree")
	}
}
