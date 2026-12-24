package proxy

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"toofanwrt/internal/config"
)

type builtCfg struct {
	DNS struct {
		Servers []any `json:"servers"`
	} `json:"dns"`
	Inbounds []struct {
		Tag      string `json:"tag"`
		Sniffing struct {
			DestOverride []string `json:"destOverride"`
		} `json:"sniffing"`
	} `json:"inbounds"`
}

func build(t *testing.T, o BuildOpts) builtCfg {
	t.Helper()
	data, _, err := BuildConfig(o)
	if err != nil {
		t.Fatal(err)
	}
	var c builtCfg
	json.Unmarshal(data, &c)
	return c
}

// Without the line's DNS the proxy server's own name must still be resolved
// outside the tunnel, or the tunnel can never come up.
func TestServerNameResolvedWithoutISPDNS(t *testing.T) {
	s, _ := ParseLink(sampleLinks[0])
	s.Address = "proxy.example.com"
	c := build(t, BuildOpts{Server: s, IranMode: config.IranTunnel})
	found := false
	for _, srv := range c.DNS.Servers {
		m, _ := srv.(map[string]any)
		if m != nil && strings.Contains(fmt.Sprint(m["domains"]), "full:proxy.example.com") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no direct resolver for the server name: %v", c.DNS.Servers)
	}
}

// The Iranian domain list is given to at most maxIranResolvers servers.
func TestIranDomainsOnFewResolvers(t *testing.T) {
	s, _ := ParseLink(sampleLinks[0])
	c := build(t, BuildOpts{Server: s, IranMode: config.IranDirect, GeoSite: true,
		ISPDNS: []string{"192.168.8.1", "192.168.8.2", "10.0.0.1"}})
	n := 0
	for _, srv := range c.DNS.Servers {
		if m, _ := srv.(map[string]any); m != nil && strings.Contains(fmt.Sprint(m["domains"]), "geosite:ir") {
			n++
		}
	}
	if n == 0 || n > maxIranResolvers {
		t.Fatalf("geosite:ir on %d resolvers", n)
	}
}

func TestNoQUICSniffing(t *testing.T) {
	s, _ := ParseLink(sampleLinks[0])
	for _, no := range []bool{false, true} {
		c := build(t, BuildOpts{Server: s, IranMode: config.IranDirect, NoQUIC: no})
		for _, in := range c.Inbounds {
			if in.Tag == "tproxy" && strings.Contains(strings.Join(in.Sniffing.DestOverride, ","), "quic") == no {
				t.Fatalf("NoQUIC=%v: sniffing %v", no, in.Sniffing.DestOverride)
			}
		}
	}
}
