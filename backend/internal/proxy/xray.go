package proxy

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"sort"
	"strings"

	"toofanwrt/internal/config"
)

const (
	TProxyPort = 12345
	SocksPort  = 10808
	DNSPort    = 5353
	APIAddr    = "127.0.0.1:10085" // Xray's handler API, used to swap servers live
	// Mark set on Xray's own sockets so they never get re-captured.
	OutMark = 255
)

// Iranian domains in iran.dat: "ir" holds only .ir names; Iranian sites on
// other TLDs (digikala.com, aparat.com, …) are in "other".
var assetIran = []string{"ext:iran.dat:ir", "ext:iran.dat:other"}

// iranDomains lists Iranian sites for routing and DNS: geosite:ir from the
// downloaded set (57k+ names, .ir included), else the packaged iran.dat.
func iranDomains(o BuildOpts) []string {
	switch {
	case o.GeoSite:
		return []string{"domain:ir", "geosite:ir"}
	case o.HaveIran:
		return append([]string{"domain:ir"}, assetIran...)
	}
	return []string{"domain:ir"}
}

type BuildOpts struct {
	Server    config.Server
	IranMode  string // config.IranDirect | IranTunnel | IranBlock
	BlockAds  bool
	ISPDNS    []string // resolvers of the upstream line, used for Iranian names
	SecureDNS []string // resolvers used through the tunnel
	// IranDNS: the domestic DNS the user chose (Shecan, Electro, …); it
	// answers Iranian names first, outside the tunnel.
	IranDNS   []string
	HaveIran  bool // iran.dat is installed
	HaveGeoIP bool // geoip.dat is installed (for geoip:ir without the kernel set)
	// GeoSite: the chocolate4u geosite.dat/geoip.dat are installed, which
	// carry geosite:ir, category-ads-all, malware, phishing, … (preferred
	// over the packaged iran.dat).
	GeoSite      bool
	BlockMalware bool // malware, phishing and crypto-mining domains/IPs
	// KernelIran: Iranian IP ranges are already excluded in nftables, so Xray
	// doesn't need to load the 20+ MB geoip.dat (slow on router CPUs).
	KernelIran bool
	// AllHosts are the hostnames of every configured server; they are always
	// resolved outside the tunnel, so switching servers never changes DNS.
	AllHosts []string
	// NoQUIC: the firewall refuses QUIC before it reaches Xray, so QUIC
	// sniffing (decrypting every Initial packet) is left out.
	NoQUIC bool
	// Mux lets connections share tunnel connections, see mux.go.
	Mux bool
}

// maxIranResolvers caps how many resolvers get the Iranian domain list. Xray
// builds a separate matcher (57k+ names for geosite:ir) per DNS server, which
// on a router CPU added seconds to every start and megabytes of memory.
const maxIranResolvers = 2

var privateCIDRs = []string{
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16",
	"172.16.0.0/12", "192.168.0.0/16", "224.0.0.0/4", "240.0.0.0/4", "fc00::/7", "fe80::/10",
}

// ProxyOutbound builds the "proxy" outbound for a server, adapted to the
// running Xray version.
func ProxyOutbound(srv config.Server) (*XOutbound, error) {
	ob, _, err := Outbound(srv.Link)
	if err != nil {
		return nil, err
	}
	ob.Tag = "proxy"
	if ob.StreamSettings == nil {
		ob.StreamSettings = &StreamSettings{}
	}
	if ob.StreamSettings.Sockopt == nil {
		ob.StreamSettings.Sockopt = map[string]any{}
	}
	ob.StreamSettings.Sockopt["mark"] = OutMark
	if _, bound := ob.StreamSettings.Sockopt["interface"]; !bound {
		ob.StreamSettings.Sockopt["domainStrategy"] = "UseIPv4"
	}
	if err := adaptOutbound(ob); err != nil {
		return nil, err
	}
	return ob, nil
}

// BuildConfig renders the full Xray config for the transparent proxy. It
// also returns a fingerprint of everything except the proxy outbound: when
// only that differs, the running Xray can swap servers live.
func BuildConfig(o BuildOpts) (cfgJSON []byte, baseFP string, err error) {
	ob, err := ProxyOutbound(o.Server)
	if err != nil {
		return nil, "", err
	}
	if o.Mux {
		addMux(ob)
	}

	isp := ispResolvers(o.ISPDNS)
	hostDoms := []string{}
	hosts := append([]string{o.Server.Address}, o.AllHosts...)
	seen := map[string]bool{}
	for _, h := range hosts {
		// Proxy hostnames must be resolved outside the tunnel.
		if h != "" && net.ParseIP(h) == nil && !seen[h] {
			seen[h] = true
			hostDoms = append(hostDoms, "full:"+h)
		}
	}
	sort.Strings(hostDoms)
	var iranDoms []string
	if o.IranMode == config.IranDirect {
		iranDoms = iranDomains(o)
	}

	// Iranian names must get Iranian answers: many Iranian sites sit on CDNs
	// that hand foreign resolvers a foreign edge, which then isn't
	// recognised as Iranian (and may not even be reachable from Iran). So
	// they are asked of the line's own resolvers, then of Iranian public
	// ones, never of foreign resolvers.
	// A chosen domestic DNS answers Iranian names even when Iranian traffic
	// goes through the tunnel (blocked sites need no answers).
	dnsIran := iranDoms
	if dnsIran == nil && len(o.IranDNS) > 0 && o.IranMode != config.IranBlock {
		dnsIran = iranDomains(o)
	}
	var dnsServers []any
	// Without the line's resolvers the proxy servers' own names would only be
	// asked of the secure resolvers, which run through the tunnel that needs
	// those very names to come up: it never connected. Iranian public
	// resolvers then answer them directly.
	bootstrap := isp
	if len(bootstrap) == 0 {
		bootstrap = iranResolvers
	}
	directDNS := append([]string{}, bootstrap...)
	iranLeft := maxIranResolvers
	for _, ip := range o.IranDNS {
		if len(dnsIran) == 0 || iranLeft == 0 {
			break
		}
		iranLeft--
		dnsServers = append(dnsServers, map[string]any{
			"address": ip, "port": 53, "domains": dnsIran, "skipFallback": true,
		})
		directDNS = append(directDNS, ip)
	}
	for _, ip := range bootstrap {
		doms := hostDoms
		if !foreignResolver[ip] && iranLeft > 0 && len(dnsIran) > 0 {
			iranLeft--
			doms = append(append([]string{}, hostDoms...), dnsIran...)
		}
		if len(doms) > 0 {
			dnsServers = append(dnsServers, map[string]any{
				"address": ip, "port": 53, "domains": doms, "skipFallback": true,
			})
		}
	}
	if len(dnsIran) > 0 && len(o.IranDNS) == 0 {
		for _, ip := range iranResolvers {
			if iranLeft == 0 {
				break
			}
			if contains(bootstrap, ip) {
				continue
			}
			iranLeft--
			dnsServers = append(dnsServers, map[string]any{
				"address": ip, "port": 53, "domains": dnsIran, "skipFallback": true,
			})
			directDNS = append(directDNS, ip)
		}
	}
	secure := o.SecureDNS
	if len(secure) == 0 {
		secure = []string{"https://1.1.1.1/dns-query"}
	}
	for _, d := range secure {
		dnsServers = append(dnsServers, d)
	}
	if len(secure) < 2 && !strings.HasPrefix(secure[0], "https://8.8.8.8") {
		dnsServers = append(dnsServers, "https://8.8.8.8/dns-query")
	}
	// Last resort if DoH is blocked on the server's side: plain DNS, also
	// through the tunnel (not in directDNS, so the dns-internal rule
	// sends it to the proxy).
	if !contains(directDNS, "1.1.1.1") {
		dnsServers = append(dnsServers, "1.1.1.1")
	}

	var rules []any
	rules = append(rules,
		map[string]any{"type": "field", "inboundTag": []string{"dns-in"}, "outboundTag": "dns-out"},
	)
	if len(directDNS) > 0 {
		rules = append(rules, map[string]any{"type": "field", "ip": directDNS, "port": "53", "outboundTag": "direct"})
	}
	rules = append(rules,
		map[string]any{"type": "field", "inboundTag": []string{"dns-internal"}, "outboundTag": "proxy"},
		map[string]any{"type": "field", "ip": privateCIDRs, "outboundTag": "direct"},
	)
	if o.BlockMalware && o.GeoSite {
		rules = append(rules,
			map[string]any{"type": "field", "domain": []string{"geosite:malware", "geosite:phishing", "geosite:cryptominers"}, "outboundTag": "block"},
			map[string]any{"type": "field", "ip": []string{"geoip:malware"}, "outboundTag": "block"})
	}
	switch {
	case o.BlockAds && o.GeoSite:
		rules = append(rules, map[string]any{"type": "field", "domain": []string{"geosite:category-ads-all"}, "outboundTag": "block"})
	case o.BlockAds && o.HaveIran:
		rules = append(rules, map[string]any{"type": "field", "domain": []string{"ext:iran.dat:ads"}, "outboundTag": "block"})
	}
	if o.IranMode == config.IranDirect || o.IranMode == config.IranBlock {
		to := "direct"
		if o.IranMode == config.IranBlock {
			to = "block"
		}
		rules = append(rules, map[string]any{"type": "field", "domain": iranDomains(o), "outboundTag": to})
		if !o.KernelIran && o.HaveGeoIP {
			rules = append(rules, map[string]any{"type": "field", "ip": []string{"geoip:ir"}, "outboundTag": to})
		}
	}
	rules = append(rules, map[string]any{"type": "field", "network": "tcp,udp", "outboundTag": "proxy"})

	dnsCfg := map[string]any{
		"tag":           "dns-internal",
		"queryStrategy": "UseIPv4",
		"servers":       dnsServers,
	}
	if XrayVersion[0] >= 26 {
		// Answer repeat lookups from cache at once, even just after expiry
		// (refreshed in the background), and race the resolvers. Asked one
		// by one (2.6.3), one slow resolver behind the server cost every
		// lookup up to 4 s per resolver, and so did every name that does
		// not exist (Xray tries the next resolver on NXDOMAIN): the tunnel
		// was "connected" but pages hardly opened.
		dnsCfg["serveStale"] = true
		dnsCfg["serveExpiredTTL"] = 86400
		dnsCfg["enableParallelQuery"] = true
	}
	sockDirect := map[string]any{"mark": OutMark}
	// Browsers also ask for HTTPS/SVCB records. Xray 26 refuses them at once;
	// older releases would drop them and make every new site wait ~5 s, so
	// there they go straight to the line's resolver instead.
	nonIPQuery, nonIPTarget := "reject", "1.1.1.1"
	if XrayVersion[0] > 0 && XrayVersion[0] < 26 {
		nonIPQuery = "skip"
		for _, ip := range isp {
			if !foreignResolver[ip] {
				nonIPTarget = ip
				break
			}
		}
	}
	sniff := []string{"http", "tls", "quic"}
	if o.NoQUIC {
		sniff = sniff[:2]
	}
	// Sniffed names replace destination IPs (routeOnly false), so IP rules
	// such as geoip:ir only match if Xray resolves the name for them.
	routeStrategy := "AsIs"
	if !o.KernelIran && o.HaveGeoIP && o.IranMode != config.IranTunnel {
		routeStrategy = "IPIfNonMatch"
	}
	cfg := map[string]any{
		// No access log: Xray wrote a line for every connection and every
		// DNS query, constant work on a small CPU that nothing reads (the
		// site log comes from dnsmasq). Warnings and errors still show.
		"log": map[string]any{"loglevel": "warning", "access": "none"},
		"api": map[string]any{"tag": "api", "listen": APIAddr, "services": []string{"HandlerService"}},
		"dns": dnsCfg,
		"inbounds": []any{
			map[string]any{
				"tag": "tproxy", "port": TProxyPort, "protocol": "dokodemo-door",
				"settings":       map[string]any{"network": "tcp,udp", "followRedirect": true},
				"streamSettings": map[string]any{"sockopt": map[string]any{"tproxy": "tproxy"}},
				"sniffing": map[string]any{
					// The sniffed name replaces the IP the device resolved:
					// the server resolves it on its side, and Iranian sites
					// sent direct are re-resolved with Iranian DNS.
					"enabled": true, "routeOnly": false,
					"destOverride": sniff,
				},
			},
			map[string]any{
				"tag": "socks", "listen": "127.0.0.1", "port": SocksPort, "protocol": "socks",
				"settings": map[string]any{"udp": true},
			},
			map[string]any{
				"tag": "dns-in", "listen": "127.0.0.1", "port": DNSPort, "protocol": "dokodemo-door",
				"settings": map[string]any{"address": nonIPTarget, "port": 53, "network": "tcp,udp"},
			},
		},
		"outbounds": []any{
			ob,
			map[string]any{"tag": "direct", "protocol": "freedom",
				"settings":       map[string]any{"domainStrategy": "UseIPv4"},
				"streamSettings": map[string]any{"sockopt": sockDirect}},
			map[string]any{"tag": "block", "protocol": "blackhole"},
			map[string]any{"tag": "dns-out", "protocol": "dns",
				"settings":       map[string]any{"nonIPQuery": nonIPQuery},
				"streamSettings": map[string]any{"sockopt": sockDirect}},
		},
		"routing": map[string]any{"domainStrategy": routeStrategy, "rules": rules},
		// Only the idle limit is shorter than Xray's default (300 s), so
		// dead connections from before an outage don't pile up. The
		// half-close limits stay at their defaults (2 s / 5 s): shorter
		// ones cut replies that were still on their way.
		"policy": map[string]any{
			"levels": map[string]any{"0": map[string]any{"connIdle": 120}},
		},
	}
	outs := cfg["outbounds"].([]any)
	cfg["outbounds"] = outs[1:]
	base, _ := json.Marshal(cfg)
	sum := sha1.Sum(base)
	cfg["outbounds"] = outs
	full, err := json.MarshalIndent(cfg, "", "  ")
	return full, hex.EncodeToString(sum[:]), err
}

// BuildTestConfig makes one Xray instance that exposes a local SOCKS port
// per server, so all servers can be measured in parallel.
func BuildTestConfig(servers []config.Server, basePort int, isp []string) ([]byte, []int, []string, error) {
	errs := make([]string, len(servers))
	inbounds := []any{}
	outbounds := []any{map[string]any{"tag": "direct", "protocol": "freedom"}}
	rules := []any{}
	ports := make([]int, len(servers))
	for i, s := range servers {
		ob, err := ProxyOutbound(s)
		if err != nil {
			ports[i] = -1
			errs[i] = err.Error()
			continue
		}
		in, out := fmt.Sprintf("in%d", i), fmt.Sprintf("out%d", i)
		ob.Tag = out
		ports[i] = basePort + i
		inbounds = append(inbounds, map[string]any{
			"tag": in, "listen": "127.0.0.1", "port": ports[i], "protocol": "socks",
		})
		outbounds = append(outbounds, ob)
		rules = append(rules, map[string]any{"type": "field", "inboundTag": []string{in}, "outboundTag": out})
	}
	dnsServers := []any{}
	for _, ip := range ispResolvers(isp) {
		dnsServers = append(dnsServers, ip)
	}
	// Fallbacks queried directly (not through dnsmasq, which may point at
	// the main Xray instance while it restarts).
	dnsServers = append(dnsServers, "8.8.8.8", "1.1.1.1", "localhost")
	cfg := map[string]any{
		"log":       map[string]any{"loglevel": "error", "access": "none"},
		"dns":       map[string]any{"servers": dnsServers, "queryStrategy": "UseIPv4"},
		"inbounds":  inbounds,
		"outbounds": outbounds,
		"routing":   map[string]any{"rules": rules},
	}
	b, err := json.Marshal(cfg)
	return b, ports, errs, err
}

// Public resolvers abroad: a line configured with these gives foreign
// answers, so Iranian names aren't sent to them.
var foreignResolver = map[string]bool{
	"1.1.1.1": true, "1.0.0.1": true, "8.8.8.8": true, "8.8.4.4": true, "9.9.9.9": true,
	"149.112.112.112": true, "208.67.222.222": true, "208.67.220.220": true, "94.140.14.14": true, "94.140.15.15": true,
	"1.1.1.2": true, "1.0.0.2": true, "1.1.1.3": true, "1.0.0.3": true, "4.2.2.4": true, "4.2.2.2": true,
	"4.2.2.1": true, "114.114.114.114": true, "114.114.115.115": true, "223.5.5.5": true, "223.6.6.6": true,
	"119.29.29.29": true, "180.76.76.76": true, "8.26.56.26": true, "64.6.64.6": true, "77.88.8.8": true,
}

// IsForeignResolver reports a known public resolver abroad.
func IsForeignResolver(ip string) bool { return foreignResolver[ip] }

// IsDomesticResolver reports a known Iranian public resolver (the domestic
// providers in the DNS list and the built-in fallbacks).
func IsDomesticResolver(ip string) bool {
	if contains(iranResolvers, ip) {
		return true
	}
	for _, p := range Providers() {
		if p.Domestic && contains(p.Servers, ip) {
			return true
		}
	}
	return false
}

// Iranian public resolvers (Electro, Shecan), used for Iranian names after
// the line's own resolvers.
var iranResolvers = []string{"78.157.42.100", "185.51.200.2"}

func ispResolvers(in []string) []string {
	var out []string
	for _, s := range in {
		if ip := net.ParseIP(s); ip != nil && ip.To4() != nil && !ip.IsLoopback() {
			out = append(out, s)
		}
	}
	return out
}
