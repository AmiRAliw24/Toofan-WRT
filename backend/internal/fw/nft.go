// Package fw renders and applies the panel's own nftables table.
// It lives next to fw4 (table inet toofanwrt) so firewall reloads don't touch it.
package fw

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"toofanwrt/internal/env"
)

const (
	// DirectMark tags packets from Wi-Fi networks set to "direct"; it is set
	// in the bridge family (where the input Wi-Fi interface is still known).
	DirectMark = 0x100
	// IranBlockMark tags LAN packets for Iranian IPs when they are blocked.
	IranBlockMark = 0x200
	// QUICMark tags LAN QUIC (UDP 443) that would enter the tunnel; it is
	// refused in forward so apps switch to TCP at once.
	QUICMark   = 0x400
	Table      = "toofanwrt"
	ProxyMark  = 1
	RouteTable = 100
	// synLimit caps new TCP connections into the tunnel per second (all
	// devices together); a busy home network opens well under this.
	synLimit = 300
)

type DeviceRule struct {
	MAC      string
	IP       string
	DownKbps int
	UpKbps   int
}

// BalanceLink is one internet link in the aggregation. Its Mark (bits
// 16-23) selects the link's own routing table through an ip rule.
type BalanceLink struct {
	Dev     string
	Mark    uint32
	Weight  int
	Healthy bool
}

// BalanceMask holds the link bits of the packet and connection marks.
const BalanceMask = 0xff0000

type ScheduleRule struct {
	MACs []string
	Days []int
	From string // HH:MM
	To   string
}

type Plan struct {
	LANIfaces     []string // traffic from these is proxied
	AllIfaces     []string // every local client interface (for blocks/accounting)
	TProxy        bool     // capture traffic to Xray
	TProxyPort    int
	IranCIDRs     []string // bypassed at kernel level when non-empty
	IranBlock     bool     // IranCIDRs are refused instead of bypassed
	BypassMACs    []string
	BlockMACs     []string
	BlockIPv6     bool
	Devices       []DeviceRule
	Schedules     []ScheduleRule
	PriorityIPs   []string // marked with DSCP EF for queueing
	DirectNetdevs []string // Wi-Fi networks whose clients bypass the tunnel
	LockWAN       bool     // drop panel/SSH/LuCI connections arriving from the WAN
	WANDev        string
	WANDevs       []string // every internet link (aggregation), for the WAN lock
	PanelPorts    []int
	// Balance spreads connections over several internet links (speed
	// aggregation). Empty = off: everything follows the main routing table.
	Balance []BalanceLink
	// BalanceSticky keeps a device on one link per destination ("stable"
	// mode); otherwise every connection takes the next link in turn.
	BalanceSticky bool
	// ForceDNS answers every client DNS query (port 53, any server) from the
	// router, so the DNS chosen in the panel applies to devices that have
	// their own DNS set (8.8.8.8 on a phone, a PC's adapter settings …).
	ForceDNS bool
	// BlockQUIC refuses QUIC (UDP 443) that TProxy would capture.
	BlockQUIC bool
	// DeviceSyn caps the new TCP connections one device may open into the
	// tunnel per second (0 = no such cap), so one PC reopening hundreds at
	// once waits its turn instead of cutting everybody off.
	DeviceSyn int
}

var privateNets = []string{
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16",
	"172.16.0.0/12", "192.168.0.0/16", "224.0.0.0/4", "240.0.0.0/4",
}

func quoteList(xs []string) string {
	q := make([]string, len(xs))
	for i, x := range xs {
		q[i] = fmt.Sprintf("%q", x)
	}
	return strings.Join(q, ", ")
}

func set(name, typ string, interval bool, elems []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\tset %s {\n\t\ttype %s\n", name, typ)
	if interval {
		b.WriteString("\t\tflags interval\n\t\tauto-merge\n")
	}
	if len(elems) > 0 {
		fmt.Fprintf(&b, "\t\telements = { %s }\n", strings.Join(elems, ", "))
	}
	b.WriteString("\t}\n")
	return b.String()
}

// Render produces an nft script that atomically replaces the table.
func Render(p Plan) string {
	var b strings.Builder
	fmt.Fprintf(&b, "table inet %s\ndelete table inet %s\ntable inet %s {\n", Table, Table, Table)
	b.WriteString(set("private4", "ipv4_addr", true, privateNets))
	b.WriteString(set("iran4", "ipv4_addr", true, p.IranCIDRs))
	b.WriteString(set("bypass_mac", "ether_addr", false, p.BypassMACs))
	b.WriteString(set("block_mac", "ether_addr", false, p.BlockMACs))

	perDevice := p.TProxy && p.DeviceSyn > 0 && len(p.LANIfaces) > 0
	if perDevice {
		b.WriteString("\tset syn_src {\n\t\ttype ipv4_addr\n\t\tsize 1024\n\t\tflags dynamic,timeout\n\t\ttimeout 1m\n\t}\n")
	}

	all := p.AllIfaces
	if len(all) == 0 {
		all = p.LANIfaces
	}
	allIf := "{ " + quoteList(all) + " }"

	// Guard: blocks, schedules and IPv6 before anything else sees the packet.
	b.WriteString("\tchain guard {\n\t\ttype filter hook prerouting priority mangle - 10; policy accept;\n")
	if len(all) > 0 {
		fmt.Fprintf(&b, "\t\tiifname != %s return\n", allIf)
		if p.TProxy {
			// A client dialling Xray's own capture port would be forwarded
			// to that same address and port, which is Xray again: an endless
			// loop on every core. Captured traffic keeps its own address,
			// so nothing legitimate matches.
			fmt.Fprintf(&b, "\t\tfib daddr type local meta l4proto { tcp, udp } th dport %d drop\n", p.TProxyPort)
		}
		b.WriteString("\t\tudp dport { 67, 68 } accept\n")
		b.WriteString("\t\tether saddr @block_mac drop\n")
		for _, s := range p.Schedules {
			for _, r := range scheduleRanges(s) {
				fmt.Fprintf(&b, "\t\tether saddr { %s } %s drop\n", strings.Join(s.MACs, ", "), r)
			}
		}
		for _, d := range p.Devices {
			if d.UpKbps > 0 && d.IP != "" {
				fmt.Fprintf(&b, "\t\tip saddr %s ip daddr != @private4 limit rate over %d kbytes/second burst %d kbytes drop\n",
					d.IP, d.UpKbps/8, max(d.UpKbps/8, 64))
			}
		}
		for _, ip := range p.PriorityIPs {
			fmt.Fprintf(&b, "\t\tip saddr %s ip dscp set ef\n", ip)
		}
	}
	b.WriteString("\t}\n")

	if p.BlockIPv6 && len(all) > 0 {
		b.WriteString("\tchain no_ipv6 {\n\t\ttype filter hook forward priority filter - 5; policy accept;\n")
		fmt.Fprintf(&b, "\t\tmeta nfproto ipv6 iifname %s oifname != %s reject with icmpv6 type admin-prohibited\n", allIf, allIf)
		b.WriteString("\t}\n")
	}

	wanDevs := dedupe(append(append([]string{}, p.WANDevs...), p.WANDev))
	if len(wanDevs) > 0 && wanDevs[len(wanDevs)-1] == "" {
		wanDevs = wanDevs[:len(wanDevs)-1]
	}
	if p.LockWAN && len(wanDevs) > 0 {
		ports := []string{"22", "80", "443"}
		for _, pt := range p.PanelPorts {
			ports = append(ports, fmt.Sprint(pt))
		}
		b.WriteString("\tchain wan_lock {\n\t\ttype filter hook input priority filter - 5; policy accept;\n")
		fmt.Fprintf(&b, "\t\tiifname { %s } tcp dport { %s } drop\n", quoteList(wanDevs), strings.Join(dedupe(ports), ", "))
		b.WriteString("\t}\n")
	}

	block := p.IranBlock && len(p.IranCIDRs) > 0 && len(p.LANIfaces) > 0
	// Transparent proxy capture. Blocked Iranian traffic is only marked
	// here; it is refused in forward, where a reject can answer at once
	// instead of leaving apps waiting for a timeout.
	b.WriteString("\tchain proxy {\n\t\ttype filter hook prerouting priority mangle; policy accept;\n")
	if (p.TProxy || block) && len(p.LANIfaces) > 0 {
		fmt.Fprintf(&b, "\t\tiifname != { %s } return\n", quoteList(p.LANIfaces))
		b.WriteString("\t\tmeta nfproto ipv6 return\n")
		b.WriteString("\t\tip daddr @private4 return\n")
		if p.ForceDNS {
			b.WriteString("\t\tmeta l4proto { tcp, udp } th dport 53 return\n")
		}
		b.WriteString("\t\tether saddr @bypass_mac return\n")
		fmt.Fprintf(&b, "\t\tmeta mark & 0x%x == 0x%x return\n", DirectMark, DirectMark)
		if block {
			fmt.Fprintf(&b, "\t\tip daddr @iran4 meta mark set meta mark | 0x%x return\n", IranBlockMark)
		} else if len(p.IranCIDRs) > 0 {
			b.WriteString("\t\tip daddr @iran4 return\n")
		}
		if p.TProxy {
			if p.BlockQUIC {
				fmt.Fprintf(&b, "\t\tudp dport 443 meta mark set meta mark | 0x%x return\n", QUICMark)
			}
			// A storm of new connections (every app retrying at once when
			// the line or server drops) must not spin Xray: past the limit
			// a SYN is dropped, so apps back off on their own timers (1, 2,
			// 4 s …) instead of retrying the instant Xray resets them.
			if perDevice {
				fmt.Fprintf(&b, "\t\ttcp flags & (fin | syn | rst | ack) == syn update @syn_src { ip saddr limit rate over %d/second burst %d packets } drop\n", p.DeviceSyn, 5*p.DeviceSyn)
			}
			fmt.Fprintf(&b, "\t\ttcp flags & (fin | syn | rst | ack) == syn limit rate over %d/second burst %d packets drop\n", synLimit, 2*synLimit)
			fmt.Fprintf(&b, "\t\tmeta l4proto { tcp, udp } meta mark set %d tproxy ip to 127.0.0.1:%d accept\n", ProxyMark, p.TProxyPort)
		}
	}
	b.WriteString("\t}\n")
	if p.TProxy && p.BlockQUIC && len(p.LANIfaces) > 0 {
		// Port unreachable makes browsers fall back to TCP immediately.
		b.WriteString("\tchain quic_block {\n\t\ttype filter hook forward priority filter - 5; policy accept;\n")
		fmt.Fprintf(&b, "\t\tmeta mark & 0x%x == 0x%x reject with icmpx type port-unreachable\n", QUICMark, QUICMark)
		b.WriteString("\t}\n")
	}
	if block {
		b.WriteString("\tchain iran_block {\n\t\ttype filter hook forward priority filter - 5; policy accept;\n")
		fmt.Fprintf(&b, "\t\tmeta mark & 0x%x == 0x%x meta l4proto tcp reject with tcp reset\n", IranBlockMark, IranBlockMark)
		fmt.Fprintf(&b, "\t\tmeta mark & 0x%x == 0x%x reject with icmpx type admin-prohibited\n", IranBlockMark, IranBlockMark)
		b.WriteString("\t}\n")
	}

	if p.ForceDNS && len(all) > 0 {
		b.WriteString("\tchain dns_force {\n\t\ttype nat hook prerouting priority dstnat - 5; policy accept;\n")
		fmt.Fprintf(&b, "\t\tiifname != %s return\n", allIf)
		b.WriteString("\t\tfib daddr type local return\n")
		b.WriteString("\t\tmeta l4proto { tcp, udp } th dport 53 counter redirect to :53\n")
		b.WriteString("\t}\n")
	}

	b.WriteString(renderBalance(p, all))

	b.WriteString(renderAcct(p.Devices))
	b.WriteString("}\n")
	return b.String()
}

// renderAcct renders the per-device byte counters (upload on ingress,
// download on egress) and download limits. They are the only part that
// changes whenever a device comes or goes, so Apply can replace just them.
func renderAcct(devs []DeviceRule) string {
	var b strings.Builder
	b.WriteString("\tchain acct_up {\n\t\ttype filter hook prerouting priority mangle - 20; policy accept;\n")
	for _, d := range devs {
		if d.IP != "" {
			fmt.Fprintf(&b, "\t\tip saddr %s ip daddr != @private4 counter comment \"u %s\"\n", d.IP, d.IP)
		}
	}
	b.WriteString("\t}\n")
	b.WriteString("\tchain acct_down {\n\t\ttype filter hook postrouting priority mangle; policy accept;\n")
	for _, d := range devs {
		if d.IP == "" {
			continue
		}
		if d.DownKbps > 0 {
			fmt.Fprintf(&b, "\t\tip daddr %s ip saddr != @private4 limit rate over %d kbytes/second burst %d kbytes drop\n",
				d.IP, d.DownKbps/8, max(d.DownKbps/8, 64))
		}
		fmt.Fprintf(&b, "\t\tip daddr %s ip saddr != @private4 counter comment \"d %s\"\n", d.IP, d.IP)
	}
	b.WriteString("\t}\n")
	return b.String()
}

// renderAcctUpdate swaps only the accounting chains, in one transaction.
func renderAcctUpdate(devs []DeviceRule) string {
	return fmt.Sprintf("flush chain inet %s acct_up\nflush chain inet %s acct_down\ntable inet %s {\n%s}\n",
		Table, Table, Table, renderAcct(devs))
}

func dedupe(xs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

// scheduleRanges converts a block window to nft time matches, splitting
// windows that cross midnight. The second half belongs to the next day.
func scheduleRanges(s ScheduleRule) []string {
	days := func(shift int) string {
		if len(s.Days) == 0 || len(s.Days) == 7 {
			return ""
		}
		ds := make([]string, 0, len(s.Days))
		for _, d := range s.Days {
			ds = append(ds, fmt.Sprint((d+shift)%7))
		}
		sort.Strings(ds)
		return "meta day { " + strings.Join(ds, ", ") + " } "
	}
	if s.From == s.To {
		return []string{days(0)}
	}
	if s.From < s.To {
		return []string{fmt.Sprintf("%smeta hour %q-%q", days(0), s.From, s.To)}
	}
	return []string{
		fmt.Sprintf("%smeta hour %q-\"23:59:59\"", days(0), s.From),
		fmt.Sprintf("%smeta hour \"00:00\"-%q", days(1), s.To),
	}
}

// RenderBridge tags frames from "direct" Wi-Fi networks. It is a separate
// table so a missing kmod-nft-bridge can't break the main rules.
func RenderBridge(p Plan) string {
	var b strings.Builder
	fmt.Fprintf(&b, "table bridge %s\ndelete table bridge %s\n", Table, Table)
	if len(p.DirectNetdevs) == 0 {
		return b.String()
	}
	fmt.Fprintf(&b, "table bridge %s {\n\tchain direct_wifi {\n\t\ttype filter hook prerouting priority -200; policy accept;\n", Table)
	fmt.Fprintf(&b, "\t\tiifname { %s } meta mark set meta mark | 0x%x\n", quoteList(p.DirectNetdevs), DirectMark)
	b.WriteString("\t}\n}\n")
	return b.String()
}

var (
	bridgeOnce sync.Once
	bridgeOK   bool
)

// BridgeSupported reports whether nftables can filter in the bridge family.
func BridgeSupported() bool {
	if env.Mock {
		return true
	}
	bridgeOnce.Do(func() {
		_, err := env.RunInput(10*time.Second, "table bridge separ_probe\ndelete table bridge separ_probe\n", "nft", "-f", "-")
		bridgeOK = err == nil
	})
	return bridgeOK
}

var (
	applyMu  sync.Mutex
	lastBase string // the table without its accounting chains, as last loaded
	lastAcct string
	// lastBridge is the bridge table as last loaded.
	lastBridge string
)

// Apply loads the plan. Reloading the whole table is costly (the Iranian
// set alone has thousands of ranges to merge), so it happens only when
// something besides the device list changed: a device joining or leaving
// just swaps the accounting chains, and an unchanged plan does nothing.
func Apply(p Plan) error {
	if env.Mock {
		return nil
	}
	applyMu.Lock()
	defer applyMu.Unlock()
	// The base key keeps the devices with an upload limit: those rules live
	// in the guard chain, outside the accounting chains.
	devs := p.Devices
	var limited []DeviceRule
	for _, d := range devs {
		if d.UpKbps > 0 && d.IP != "" {
			limited = append(limited, d)
		}
	}
	p.Devices = limited
	base := Render(p)
	acct := renderAcct(devs)
	p.Devices = devs
	switch {
	case base == lastBase && acct == lastAcct && Exists():
		// unchanged
	case base == lastBase && Exists():
		if _, err := env.RunInput(10*time.Second, renderAcctUpdate(devs), "nft", "-f", "-"); err != nil {
			lastBase = ""
			return err
		}
		lastAcct = acct
	default:
		_, err := env.RunInput(20*time.Second, Render(p), "nft", "-f", "-")
		if err != nil && p.DeviceSyn > 0 {
			// A kernel without per-device limits still gets the rest.
			env.Logf("per-device connection limit unavailable: %v", err)
			p.DeviceSyn = 0
			_, err = env.RunInput(20*time.Second, Render(p), "nft", "-f", "-")
		}
		if err != nil {
			lastBase, lastAcct = "", ""
			return err
		}
		lastBase, lastAcct = base, acct
	}
	if len(p.DirectNetdevs) > 0 || BridgeSupported() {
		br := RenderBridge(p)
		if br != lastBridge {
			_, err := env.RunInput(10*time.Second, br, "nft", "-f", "-")
			if err != nil && len(p.DirectNetdevs) > 0 {
				env.Logf("per-Wi-Fi routing needs kmod-nft-bridge: %v", err)
			}
			lastBridge = ""
			if err == nil {
				lastBridge = br
			}
		}
	}
	if p.TProxy {
		OpenTunnelInput()
	}
	ensurePolicyRoute()
	return nil
}

func ensurePolicyRoute() {
	rules, _ := env.Run(5*time.Second, "ip", "rule", "show")
	if !strings.Contains(rules, fmt.Sprintf("fwmark 0x%x lookup %d", ProxyMark, RouteTable)) {
		env.Run(5*time.Second, "ip", "rule", "add", "fwmark", fmt.Sprint(ProxyMark), "table", fmt.Sprint(RouteTable))
	}
	env.Run(5*time.Second, "ip", "route", "replace", "local", "0.0.0.0/0", "dev", "lo", "table", fmt.Sprint(RouteTable))
}

// Remove deletes the table (used on uninstall / panel stop).
func Remove() {
	if env.Mock {
		return
	}
	applyMu.Lock()
	lastBase, lastAcct, lastBridge = "", "", ""
	applyMu.Unlock()
	env.Run(10*time.Second, "nft", "delete", "table", "inet", Table)
	env.Run(10*time.Second, "nft", "delete", "table", "bridge", Table)
}

// Exists reports whether our table is still loaded (fw4 restarts can't
// remove it, but a manual "nft flush ruleset" can).
func Exists() bool {
	if env.Mock {
		return true
	}
	// One small chain, not the whole table: listing the Iranian set alone
	// prints thousands of lines.
	_, err := env.Run(5*time.Second, "nft", "list", "chain", "inet", Table, "acct_up")
	return err == nil
}

// Counters returns per-IP byte totals: up and down. It runs every two
// seconds, so it lists only the two accounting chains, as text: the old
// JSON dump of the whole table (Iranian set included) and its parsing kept
// a CPU core busy on small routers.
func Counters() (up, down map[string]uint64, err error) {
	up, down = map[string]uint64{}, map[string]uint64{}
	if env.Mock {
		return
	}
	// Listed one chain per call: "list" commands fed through "nft -f"
	// print nothing on some nft builds, which left every device at 0.
	for _, ch := range []string{"acct_up", "acct_down"} {
		out, e := env.Run(10*time.Second, "nft", "list", "chain", "inet", Table, ch)
		if e != nil {
			err = e
			continue
		}
		parseCounters(out, up, down)
	}
	return
}

// parseCounters reads rules like
//
//	ip saddr 192.168.1.5 ip daddr != @private4 counter packets 3 bytes 180 comment "u 192.168.1.5"
func parseCounters(out string, up, down map[string]uint64) {
	for _, line := range strings.Split(out, "\n") {
		c := strings.Index(line, `comment "`)
		bi := strings.Index(line, " bytes ")
		if c < 0 || bi < 0 {
			continue
		}
		dir, ip, ok := strings.Cut(strings.TrimSuffix(line[c+len(`comment "`):], `"`), " ")
		if !ok {
			continue
		}
		f := strings.Fields(line[bi+len(" bytes "):])
		if len(f) == 0 {
			continue
		}
		n, perr := strconv.ParseUint(f[0], 10, 64)
		if perr != nil {
			continue
		}
		switch dir {
		case "u":
			up[ip] = n
		case "d":
			down[ip] = n
		}
	}
}

// pickMap spreads 0..total-1 over the healthy links by weight, as an nft
// anonymous map ("{ 0-1 : 0x10000, 2 : 0x20000 }") and its modulus.
func pickMap(links []BalanceLink) (string, int) {
	var parts []string
	total := 0
	for _, l := range links {
		if !l.Healthy {
			continue
		}
		w := l.Weight
		if w < 1 {
			w = 1
		}
		if w == 1 {
			parts = append(parts, fmt.Sprintf("%d : 0x%x", total, l.Mark))
		} else {
			parts = append(parts, fmt.Sprintf("%d-%d : 0x%x", total, total+w-1, l.Mark))
		}
		total += w
	}
	return "{ " + strings.Join(parts, ", ") + " }", total
}

// renderBalance: new connections pick a link once (kept in the conntrack
// mark), and every packet of the connection carries that link's mark, so
// the policy rules route it out of that link and its replies match.
//   - "speed" mode: every new connection takes the next link in weighted
//     turns (round robin), LAN and the router's own (Xray's tunnel
//     connections) alike, so several connections to one server (download
//     managers, speed tests) add the links' speeds up.
//   - "stable" mode (BalanceSticky): LAN traffic keeps one link per device
//     and destination, and the router's connections to Iranian addresses
//     one per destination, so sites that tie a login to the IP keep it.
//   - Connections coming in on a link stay on it.
//
// DNS and ICMP of the router itself are left to the main table.
func renderBalance(p Plan, all []string) string {
	if len(p.Balance) == 0 {
		return ""
	}
	var b strings.Builder
	pick, total := pickMap(p.Balance)
	b.WriteString("\tchain lb_mark {\n")
	for _, l := range p.Balance {
		fmt.Fprintf(&b, "\t\tct mark and 0x%x == 0x%x meta mark set meta mark or 0x%x return\n", BalanceMask, l.Mark, l.Mark)
	}
	b.WriteString("\t}\n")

	b.WriteString("\tchain lb_pre {\n\t\ttype filter hook prerouting priority mangle + 1; policy accept;\n")
	b.WriteString("\t\tmeta nfproto != ipv4 return\n")
	for _, l := range p.Balance {
		fmt.Fprintf(&b, "\t\tiifname %q ct state new ct mark set 0x%x return\n", l.Dev, l.Mark)
	}
	if len(all) > 0 {
		fmt.Fprintf(&b, "\t\tiifname != { %s } return\n", quoteList(all))
		fmt.Fprintf(&b, "\t\tmeta mark 0x%x return\n", ProxyMark)
		fmt.Fprintf(&b, "\t\tmeta mark and 0x%x == 0x%x return\n", IranBlockMark, IranBlockMark)
		fmt.Fprintf(&b, "\t\tmeta mark and 0x%x == 0x%x return\n", QUICMark, QUICMark)
		b.WriteString("\t\tip daddr @private4 return\n")
		b.WriteString("\t\tfib daddr type local return\n")
		if total > 0 {
			if p.BalanceSticky {
				fmt.Fprintf(&b, "\t\tct state new ct mark and 0x%x == 0 ct mark set jhash ip saddr . ip daddr mod %d seed 0x70f4 map %s\n", BalanceMask, total, pick)
			} else {
				fmt.Fprintf(&b, "\t\tct state new ct mark and 0x%x == 0 ct mark set numgen inc mod %d map %s\n", BalanceMask, total, pick)
			}
		}
		b.WriteString("\t\tjump lb_mark\n")
	}
	b.WriteString("\t}\n")

	b.WriteString("\tchain lb_out {\n\t\ttype route hook output priority mangle + 1; policy accept;\n")
	b.WriteString("\t\tmeta nfproto != ipv4 return\n")
	b.WriteString("\t\tip daddr @private4 return\n")
	b.WriteString("\t\tfib daddr type local return\n")
	fmt.Fprintf(&b, "\t\tmeta mark and 0x%x != 0 return\n", BalanceMask)
	b.WriteString("\t\tmeta l4proto { icmp, igmp } return\n")
	b.WriteString("\t\tmeta l4proto { tcp, udp } th dport 53 return\n")
	if total > 0 {
		if p.BalanceSticky {
			fmt.Fprintf(&b, "\t\tct state new ct mark and 0x%x == 0 ip daddr @iran4 ct mark set jhash ip daddr mod %d seed 0x70f4 map %s\n", BalanceMask, total, pick)
		}
		fmt.Fprintf(&b, "\t\tct state new ct mark and 0x%x == 0 ct mark set numgen inc mod %d map %s\n", BalanceMask, total, pick)
	}
	b.WriteString("\t\tjump lb_mark\n")
	b.WriteString("\t}\n")
	return b.String()
}
