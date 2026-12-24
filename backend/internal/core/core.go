// Package core wires the subsystems together and keeps the firewall and
// DNS in sync with the proxy state and per-device settings.
package core

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"toofanwrt/internal/firmware"
	"toofanwrt/internal/multiwan"

	"toofanwrt/internal/config"
	"toofanwrt/internal/devices"
	"toofanwrt/internal/dnsctl"
	"toofanwrt/internal/env"
	"toofanwrt/internal/fw"
	"toofanwrt/internal/gaming"
	"toofanwrt/internal/geo"
	"toofanwrt/internal/led"
	"toofanwrt/internal/luci"
	"toofanwrt/internal/netinfo"
	"toofanwrt/internal/proxy"
	"toofanwrt/internal/sitelog"
	"toofanwrt/internal/system"
	"toofanwrt/internal/wifi"
)

type Core struct {
	Store     *config.Store
	Sampler   *system.Sampler
	Devices   *devices.Tracker
	Proxy     *proxy.Manager
	Quality   *Quality
	Speed     SpeedTest
	Bloat     gaming.Bloat
	LED       *led.Controller
	Incidents *Incidents
	Sites     *sitelog.Log
	Balance   *multiwan.Manager
	Journal   *journal
	// PanelPorts are the ports the UI listens on (for the WAN lock).
	PanelPorts []int

	applyMu sync.Mutex
	sqmKey  string

	infoMu   sync.Mutex
	lineInfo netinfo.Info
	exitInfo netinfo.Info
	exitFor  string
	pending  chan struct{}
	meter    speedMeter
	// engineGuardAt: when the CPU guard last found Xray spinning (its
	// goroutine only).
	engineGuardAt time.Time
	ispMu         sync.Mutex
	ispLast       []string
	iranMu        sync.RWMutex
	iranCIDRs     []string     // guarded by iranMu; replaced when geo files update
	lastErr       atomic.Value // string: the last firewall error, read by the API while apply runs
}

func New(store *config.Store, xrayBin, xrayCompatBin string) *Core {
	c := &Core{
		Store:   store,
		Sampler: system.NewSampler(),
		Devices: devices.NewTracker(),
		pending: make(chan struct{}, 1),
	}
	c.Proxy = &proxy.Manager{
		Store:         store,
		XrayBin:       xrayBin,
		XrayCompatBin: xrayCompatBin,
		ISPDNS:        c.ispDNS,
		OnModeChange:  c.RequestApply,
		KernelIran:    func() bool { return len(c.iran()) > 0 },
		NetUp:         c.netUp,
	}
	c.Journal = newJournal("/etc/toofanwrt/journal.jsonl")
	c.Proxy.OnEvent = c.Journal.Add
	c.Proxy.Init()
	c.Proxy.SeedEvents(c.Journal.Events(40))
	c.Balance = multiwan.New()
	c.Balance.OnChange = c.RequestApply
	bc := store.View().Balance
	c.Balance.Configure(bc.Enabled, bc.Weights)
	c.Quality = NewQuality(c)
	c.Incidents = NewIncidents("/etc/toofanwrt/incidents.json")
	c.LED = led.New()
	c.LED.Config = func() config.LED { return c.Store.View().LED }
	c.LED.Status = c.ledStatus
	c.Devices.OnIPsChanged = c.RequestApply
	c.Sites = sitelog.New(c.Devices.MACForIP)
	lastFP := proxyFingerprint(store.View())
	var fpMu sync.Mutex
	store.OnChange(func() {
		bc := store.View().Balance
		c.Balance.Configure(bc.Enabled, bc.Weights)
		c.RequestApply()
		fpMu.Lock()
		defer fpMu.Unlock()
		// Only proxy/DNS edits concern the engine; renaming a device must not
		// make the watchdog re-test servers.
		if fp := proxyFingerprint(store.View()); fp != lastFP {
			lastFP = fp
			c.Proxy.Kick()
		}
	})
	devices.SetGuestIfaces(wifi.GuestIfnames)
	return c
}

func (c *Core) Start() {
	c.loadIran()
	go c.Sampler.Run()
	go c.Devices.Run()
	go c.applyLoop()
	go c.Proxy.Run()
	go c.Quality.Run()
	go c.guardLoop()
	go c.cpuGuardLoop()
	go c.uplinkGuardLoop()
	go c.LED.Run()
	go c.nightly()
	go c.infoLoop()
	go c.speedLoop()
	go c.geoLoop()
	go c.Balance.Run()
	proxy.LoadProviders()
	if !env.Mock {
		go c.providersLoop()
	}
	firmware.RemoveLuci = luci.Remove
	firmware.OnHealed = func() {
		c.RequestApply()
		c.Proxy.Kick()
	}
	firmware.AfterBoot()
}

// iran returns the Iranian IPv4 ranges loaded from geoip.dat.
func (c *Core) iran() []string {
	c.iranMu.RLock()
	defer c.iranMu.RUnlock()
	return c.iranCIDRs
}

// UpdateGeo fetches fresh geo files, reloads the kernel's Iranian set and
// restarts Xray on them; if Xray won't start, the previous files return.
func (c *Core) UpdateGeo() (geo.Meta, error) {
	m, err := geo.Update()
	if err != nil {
		return m, err
	}
	c.loadIran()
	c.RequestApply()
	if err := c.Proxy.Restart(); err != nil {
		geo.Rollback()
		c.loadIran()
		c.RequestApply()
		c.Proxy.Restart()
		return m, fmt.Errorf("Xray did not start with the new geo files, the previous ones were restored: %v", err)
	}
	env.Logf("geo files updated to %s", m.Tag)
	return m, nil
}

// ReloadGeo applies geo files that changed on disk (rollback).
func (c *Core) ReloadGeo() {
	c.loadIran()
	c.RequestApply()
	go c.Proxy.Restart()
}

// geoLoop keeps the geo files current: first download soon after boot,
// then weekly (when auto-update is on). Failures retry hourly.
func (c *Core) geoLoop() {
	time.Sleep(90 * time.Second) // let the line and the tunnel come up
	for {
		wait := 6 * time.Hour
		if c.Store.View().Geo.AutoUpdate && !geo.CurrentJob().Running {
			m := geo.LoadMeta()
			if !geo.Downloaded() || time.Since(time.Unix(m.UpdatedAt, 0)) > 7*24*time.Hour {
				if _, err := c.UpdateGeo(); err != nil {
					env.Logf("geo update: %v", err)
					wait = time.Hour
				}
			}
		}
		time.Sleep(wait)
	}
}

// infoLoop keeps the line's and the tunnel's public IP/ISP fresh.
func (c *Core) infoLoop() {
	lastWAN := ""
	for {
		w := c.Sampler.WAN()
		c.infoMu.Lock()
		line, exit, exitFor := c.lineInfo, c.exitInfo, c.exitFor
		c.infoMu.Unlock()
		now := time.Now().Unix()
		if w.Up && (w.IP != lastWAN || now-line.At > 900 || (line.Error != "" && now-line.At > 60)) {
			lastWAN = w.IP
			li := netinfo.Lookup(0)
			c.infoMu.Lock()
			c.lineInfo = li
			c.infoMu.Unlock()
		}
		st := c.Proxy.Status()
		if st.Mode == proxy.ModeConnected {
			if st.ActiveID != exitFor || now-exit.At > 600 || (exit.Error != "" && now-exit.At > 60) {
				ei := netinfo.Lookup(proxy.SocksPort)
				c.infoMu.Lock()
				c.exitInfo, c.exitFor = ei, st.ActiveID
				c.infoMu.Unlock()
			}
		} else if exitFor != "" {
			c.infoMu.Lock()
			c.exitInfo, c.exitFor = netinfo.Info{}, ""
			c.infoMu.Unlock()
		}
		time.Sleep(20 * time.Second)
	}
}

// PublicInfo returns the line's ISP/IP and the tunnel exit (if connected).
func (c *Core) PublicInfo() (line, exit netinfo.Info) {
	c.infoMu.Lock()
	defer c.infoMu.Unlock()
	return c.lineInfo, c.exitInfo
}

func (c *Core) ledStatus() led.Status {
	w := c.Sampler.WAN()
	sp := c.Speed.Get()
	grade := "bad"
	switch {
	case sp.DownMbps >= 20:
		grade = "ok"
	case sp.DownMbps >= 5:
		grade = "mid"
	}
	q := c.Quality.Last()
	mbps, _ := c.SpeedEstimate()
	return led.Status{
		SpeedMbps: mbps,
		WANUp:     w.Up, ProxyMode: c.Proxy.Mode(), Split: c.Store.View().Proxy.SplitIran,
		ExtPingMs: q.Ext, SpeedTest: sp.Running, SpeedGrade: grade,
	}
}

// nightly runs the 04:00 maintenance: smart Wi-Fi channel selection.
func (c *Core) nightly() {
	last := ""
	for {
		time.Sleep(time.Minute)
		now := env.Now()
		day := now.Format("2006-01-02")
		if now.Hour() != 4 || last == day {
			continue
		}
		last = day
		if c.Store.View().SmartWiFi {
			for _, band := range []string{"2g", "5g"} {
				if _, err := wifi.Optimize(band, true); err != nil {
					env.Logf("smart wifi %s: %v", band, err)
				}
			}
		}
	}
}

// applySQM (re)installs the shaper when settings or the WAN device change.
func (c *Core) applySQM(cfg *config.Config) {
	wan := c.Sampler.WAN().Device
	down, up := 0, 0
	if cfg.SQM.Enabled {
		down, up = cfg.SQM.DownMbps*1000, cfg.SQM.UpMbps*1000
	}
	key := strings.Join([]string{wan, strconv.Itoa(down), strconv.Itoa(up)}, "/")
	if key == c.sqmKey || wan == "" {
		return
	}
	c.sqmKey = key
	if err := gaming.ApplySQM(wan, down, up); err != nil {
		env.Logf("sqm: %v", err)
		c.sqmKey = ""
	}
}

// RestartMarker exists while the updater restarts the panel; the firewall
// and DNS are then left in place so traffic can't leak around the tunnel.
const RestartMarker = "/tmp/toofanwrt-restarting"

func (c *Core) Shutdown() {
	c.Proxy.Stop()
	c.Store.Flush()
	c.Devices.SaveUsage()
	c.Quality.Save()
	if _, err := os.Stat(RestartMarker); err == nil {
		os.Remove(RestartMarker)
		return
	}
	gaming.RemoveSQM(c.Sampler.WAN().Device)
	c.Balance.Stop()
	fw.Remove()
	dnsctl.Remove()
}

func (c *Core) loadIran() {
	p := geo.FirstExisting(geo.GeoIPPaths)
	if p == "" {
		env.Logf("geoip.dat not found; Iran split runs inside Xray only")
		return
	}
	cidrs, err := geo.CountryCIDRs(p, "ir")
	if err != nil {
		env.Logf("geoip: %v", err)
		return
	}
	c.iranMu.Lock()
	c.iranCIDRs = cidrs
	c.iranMu.Unlock()
	env.Logf("loaded %d Iranian networks", len(cidrs))
}

// ispDNS returns the upstream line's resolvers. The last non-empty list is
// kept through an outage: the list feeds Xray's config, and a list that
// blinked empty on every line flap meant a full Xray restart, with its geo
// files reloaded, each time. The line's order is kept: its first resolver
// (usually the modem) answers Iranian names; sorting put a public foreign
// one such as 114.114.114.114 first.
func (c *Core) ispDNS() []string {
	var cur []string
	w := c.Sampler.WAN()
	switch {
	case len(w.DNS) > 0:
		cur = w.DNS
	case env.Mock:
		cur = []string{"192.168.1.1"}
	default:
		if st, err := system.WANStatus(); err == nil {
			cur = st.DNS
		}
	}
	cur = domesticOnly(cur, c.iran())
	c.ispMu.Lock()
	defer c.ispMu.Unlock()
	if len(cur) > 0 {
		c.ispLast = append([]string(nil), cur...)
	}
	return append([]string(nil), c.ispLast...)
}

// ISPDNS is the line's resolvers the router actually uses, and those the
// line offered but were left out as foreign (for the DNS page).
func (c *Core) ISPDNS() (used, ignored []string) {
	used = c.ispDNS()
	for _, d := range c.rawISPDNS() {
		if !slices.Contains(used, d) {
			ignored = append(ignored, d)
		}
	}
	return used, ignored
}

// domesticOnly drops foreign public resolvers from the line's list. Some
// modems hand out a public one abroad as the second DNS (Mobinnet's gives
// 114.114.114.114, a Chinese resolver): Iranian names were then also asked
// of it, and its answers point Iranian CDNs at foreign edges, so Iranian
// sites opened slowly or not at all, and with the tunnel off dnsmasq used
// it for everything. Kept: private addresses (the modem), addresses inside
// Iran, and known Iranian resolvers. If nothing is left the list stays.
func domesticOnly(list, iranCIDRs []string) []string {
	var out []string
	for _, s := range list {
		ip := net.ParseIP(s)
		switch {
		case ip == nil || ip.To4() == nil:
			continue // IPv6 resolvers: the router runs on IPv4
		case ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified():
		case proxy.IsDomesticResolver(s):
		case proxy.IsForeignResolver(s):
			continue
		case len(iranCIDRs) > 0:
			if !inCIDRs(s, iranCIDRs) {
				continue
			}
		}
		out = append(out, s)
	}
	if len(out) == 0 {
		return list
	}
	return out
}

// netTargets answer on the open internet without DNS: public resolvers
// abroad and in Iran (the ISP's own resolvers are added at run time).
var netTargets = []string{"1.1.1.1:443", "8.8.8.8:443", "9.9.9.9:443", "178.22.122.100:53", "185.51.200.2:53"}

// netUp reports whether the internet works outside the tunnel, so the
// proxy watchdog can tell a dead line from a dead server. The router's own
// connections never go through Xray, and only IP addresses are dialled, so
// a broken tunnel (or tunnel DNS) can't make this fail.
func (c *Core) netUp() bool {
	if env.Mock {
		_, err := os.Stat(filepath.Join(env.DataDir, "netdown"))
		return err != nil // touch <data>/netdown to simulate an outage
	}
	targets := append([]string{}, netTargets...)
	for _, d := range c.ispDNS() {
		if ip := net.ParseIP(d); ip != nil && !ip.IsPrivate() && !ip.IsLoopback() {
			targets = append(targets, net.JoinHostPort(d, "53"))
		}
	}
	ok := make(chan bool, len(targets))
	for _, t := range targets {
		go func(t string) {
			cn, err := net.DialTimeout("tcp", t, 3*time.Second)
			if err == nil {
				cn.Close()
			}
			ok <- err == nil
		}(t)
	}
	for range targets {
		if <-ok {
			return true // the rest finish on their own within 3 s
		}
	}
	return false
}

// Reapply forces a full refresh, including the shaper (after WAN restarts).
func (c *Core) Reapply() {
	c.applyMu.Lock()
	c.sqmKey = ""
	c.applyMu.Unlock()
	c.RequestApply()
}

// RequestApply schedules a (debounced) firewall + DNS refresh.
func (c *Core) RequestApply() {
	select {
	case c.pending <- struct{}{}:
	default:
	}
}

func (c *Core) applyLoop() {
	for range c.pending {
		time.Sleep(300 * time.Millisecond)
		c.apply()
	}
}

// guardLoop re-applies our table if something (a manual nft flush) removed
// it, and follows Wi-Fi interface renames after Wi-Fi reloads.
func (c *Core) guardLoop() {
	last := ""
	for {
		time.Sleep(30 * time.Second)
		if !fw.Exists() {
			env.Logf("nft table missing, restoring")
			c.RequestApply()
		} else if c.Proxy.Capturing() {
			fw.OpenTunnelInput() // a firewall reload drops it
		}
		// Without dnsmasq the whole network loses DNS.
		if !dnsctl.Running() {
			env.Logf("dnsmasq is not running, recovering")
			dnsctl.Recover()
		}
		k := strings.Join(c.directNetdevs(c.Store.View()), ",") + "|" + strings.Join(c.ispDNS(), ",")
		if k != last {
			last = k
			c.RequestApply()
		}
		// ToofanWrt stays the router's web interface: LuCI installed
		// later is moved to its side port.
		if _, err := luci.Guard(); err != nil {
			env.Logf("web guard: %v", err)
		}
	}
}

// directNetdevs resolves "direct" Wi-Fi networks to their current devices.
func (c *Core) directNetdevs(cfg *config.Config) []string {
	if len(cfg.WiFiRoutes) == 0 {
		return nil
	}
	devs := wifi.Netdevs()
	var out []string
	for sec, route := range cfg.WiFiRoutes {
		if route == "direct" && devs[sec] != "" {
			out = append(out, devs[sec])
		}
	}
	sort.Strings(out)
	return out
}

func lanIfaces(guest bool) (proxied, all []string) {
	if env.Mock {
		return []string{"br-lan"}, []string{"br-lan", "br-guest"}
	}
	dev := func(name string) string {
		out, err := env.Ubus("network.interface."+name, "status", "")
		if err != nil {
			return ""
		}
		var s struct {
			L3 string `json:"l3_device"`
		}
		json.Unmarshal([]byte(out), &s)
		return s.L3
	}
	lan := dev("lan")
	if lan == "" {
		lan = "br-lan"
	}
	proxied, all = []string{lan}, []string{lan}
	if g := dev(wifi.GuestNet); g != "" {
		all = append(all, g)
		if guest {
			proxied = append(proxied, g)
		}
	}
	return
}

func (c *Core) apply() {
	c.applyMu.Lock()
	defer c.applyMu.Unlock()
	cfg := c.Store.View()
	ips := c.Devices.IPs()

	proxied, all := lanIfaces(cfg.Proxy.GuestProxy)
	plan := fw.Plan{
		LANIfaces:  proxied,
		AllIfaces:  all,
		TProxy:     c.Proxy.Capturing(),
		TProxyPort: proxy.TProxyPort,
		BlockIPv6:  cfg.Proxy.Enabled && cfg.Proxy.BlockIPv6,
		LockWAN:    cfg.LockWAN,
		WANDev:     c.Sampler.WAN().Device,
		PanelPorts: append(append([]int{}, c.PanelPorts...), luci.AltPort),
		ForceDNS:   !cfg.DNS.ClientDNS,
		BlockQUIC:  !cfg.Proxy.AllowQUIC,
		Balance:    c.Balance.Plan(),
		// "speed" (the default) spreads every connection.
		BalanceSticky: cfg.Balance.Mode == "stable",
	}
	// With shared connections a new one costs almost nothing; without, each
	// is a TLS handshake and about eight a second fill the router's CPU.
	plan.DeviceSyn = 60
	if !c.Proxy.CheapConnections() {
		plan.DeviceSyn = 6
	}
	for _, l := range plan.Balance {
		plan.WANDevs = append(plan.WANDevs, l.Dev)
	}
	switch {
	case cfg.Proxy.IranMode == config.IranDirect:
		plan.IranCIDRs = c.iran()
	case cfg.Proxy.IranMode == config.IranBlock && cfg.Proxy.Enabled:
		plan.IranCIDRs = c.iran()
		plan.IranBlock = len(plan.IranCIDRs) > 0
	}
	plan.DirectNetdevs = c.directNetdevs(cfg)
	for mac, d := range cfg.Devices {
		if d.Blocked {
			plan.BlockMACs = append(plan.BlockMACs, mac)
		}
		if d.Direct {
			plan.BypassMACs = append(plan.BypassMACs, mac)
		}
		if d.Priority && ips[mac] != "" {
			plan.PriorityIPs = append(plan.PriorityIPs, ips[mac])
		}
	}
	for mac, ip := range ips {
		d := cfg.Devices[mac]
		plan.Devices = append(plan.Devices, fw.DeviceRule{MAC: mac, IP: ip, DownKbps: d.DownKbps, UpKbps: d.UpKbps})
	}
	for _, s := range cfg.Schedules {
		if s.Enabled && len(s.MACs) > 0 {
			plan.Schedules = append(plan.Schedules, fw.ScheduleRule{MACs: lower(s.MACs), Days: s.Days, From: s.From, To: s.To})
		}
	}
	if err := fw.Apply(plan); err != nil {
		c.lastErr.Store(err.Error())
		env.Logf("firewall: %v", err)
	} else {
		c.lastErr.Store("")
	}

	dp := dnsctl.Plan{LogQueries: cfg.DNS.LogSites}
	c.Sites.SetEnabled(cfg.DNS.LogSites)
	if c.Proxy.UseTunnelDNS() {
		dp.TunnelPort = proxy.DNSPort
	} else if p := proxy.FindProvider(cfg.DNS.Provider); p != nil && len(p.Servers) > 0 {
		dp.Servers = p.Servers
	} else if cfg.DNS.Provider == "custom" && cfg.DNS.Custom != "" && !strings.Contains(cfg.DNS.Custom, "://") {
		dp.Servers = strings.Fields(strings.ReplaceAll(cfg.DNS.Custom, ",", " "))
	} else if isp := c.ispDNS(); len(isp) > 0 && !sameSet(isp, c.rawISPDNS()) {
		// The line's own list held a foreign resolver: only the domestic
		// ones are used (guardLoop follows changes of the list).
		dp.Servers = isp
	}
	if err := dnsctl.Apply(dp); err != nil {
		env.Logf("dns: %v", err)
	}
	c.applySQM(cfg)
}

func (c *Core) LastError() string { s, _ := c.lastErr.Load().(string); return s }

// proxyFingerprint ignores the measurement fields of servers (latency, test
// time/error): they change on every test and are not settings.
func proxyFingerprint(cfg *config.Config) string {
	p := cfg.Proxy
	p.Servers = append([]config.Server(nil), p.Servers...)
	for i := range p.Servers {
		p.Servers[i].LatencyMs, p.Servers[i].TestedAt, p.Servers[i].TestError = 0, 0, ""
	}
	b, _ := json.Marshal([]any{p, cfg.DNS})
	return string(b)
}

func lower(xs []string) []string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = strings.ToLower(x)
	}
	return out
}

// rawISPDNS is the line's resolver list as the WAN reports it.
func (c *Core) rawISPDNS() []string {
	if w := c.Sampler.WAN(); len(w.DNS) > 0 {
		return w.DNS
	}
	if st, err := system.WANStatus(); err == nil && !env.Mock {
		return st.DNS
	}
	return nil
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	m := map[string]bool{}
	for _, x := range a {
		m[x] = true
	}
	for _, x := range b {
		if !m[x] {
			return false
		}
	}
	return true
}
