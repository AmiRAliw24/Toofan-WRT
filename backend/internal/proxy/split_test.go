package proxy

import "testing"

func TestSplitLinksKeepsSpacedNames(t *testing.T) {
	in := "vless://u@a.com:443?security=none#My Server  vless://u@b.com:443#B\r\nvmess://abc\nss://x@c.com:1#Two Words Here"
	got := splitLinks(in)
	want := []string{"vless://u@a.com:443?security=none#My Server", "vless://u@b.com:443#B", "vmess://abc", "ss://x@c.com:1#Two Words Here"}
	if len(got) != len(want) {
		t.Fatalf("got %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: %q, want %q", i, got[i], want[i])
		}
	}
}

func TestShadowsocksPluginRefused(t *testing.T) {
	if _, _, err := Outbound("ss://YWVzLTI1Ni1nY206cGFzcw@1.2.3.4:8388?plugin=obfs-local%3Bobfs%3Dhttp#x"); err == nil {
		t.Fatal("a plugin link must be refused, Xray can't run it")
	}
}
