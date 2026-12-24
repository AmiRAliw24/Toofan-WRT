// Package config holds the persistent panel settings, stored as one JSON file.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"toofanwrt/internal/env"
)

type Server struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Link     string `json:"link"`
	Protocol string `json:"protocol"`
	Address  string `json:"address"`
	Port     int    `json:"port"`
	Network  string `json:"network"`
	Security string `json:"security"`
	SubID    string `json:"subId,omitempty"`
	// Last test result; LatencyMs < 0 means the test failed.
	LatencyMs int    `json:"latencyMs"`
	TestedAt  int64  `json:"testedAt,omitempty"`
	TestError string `json:"testError,omitempty"`
}

type Subscription struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	URL       string `json:"url"`
	UpdatedAt int64  `json:"updatedAt,omitempty"`
	Error     string `json:"error,omitempty"`
	Count     int    `json:"count"`
}

// OpenVPNProfile is an imported .ovpn file; its server entry links to it
// as openvpn://<id>.
type OpenVPNProfile struct {
	ID       string `json:"id"`
	Config   string `json:"config"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// OpenVPNProfiles accepts the old single-object form (version 1) as empty.
type OpenVPNProfiles []OpenVPNProfile

func (p *OpenVPNProfiles) UnmarshalJSON(b []byte) error {
	if len(b) == 0 || b[0] != '[' {
		*p = OpenVPNProfiles{}
		return nil
	}
	var list []OpenVPNProfile
	if err := json.Unmarshal(b, &list); err != nil {
		return err
	}
	*p = list
	return nil
}

type Proxy struct {
	Enabled       bool           `json:"enabled"`
	Engine        string         `json:"engine"` // xray | wireguard | openvpn
	Servers       []Server       `json:"servers"`
	Subscriptions []Subscription `json:"subscriptions"`
	ActiveID      string         `json:"activeId"`
	PreferredID   string         `json:"preferredId"`
	SplitIran     bool           `json:"splitIran"` // kept in sync with IranMode for older readers
	IranMode      string         `json:"iranMode"`  // direct | tunnel | block
	KillSwitch    bool           `json:"killSwitch"`
	BlockIPv6     bool           `json:"blockIPv6"`
	GuestProxy    bool           `json:"guestProxy"`
	// AllowQUIC sends QUIC (UDP 443) into the tunnel. Off (default): it is
	// refused at once so apps fall back to TCP. QUIC over a proxy costs the
	// router's CPU most (Xray decrypts every Initial to sniff it) and many
	// servers carry UDP badly, so pages stall before the fallback.
	AllowQUIC     bool `json:"allowQUIC"`
	AutoBest      bool `json:"autoBest"`
	SubAutoUpdate bool `json:"subAutoUpdate"`
	// Periodic tunnel health check (watchdog). Off = no periodic probes, so
	// no automatic failover; a crashed engine is still restarted.
	HealthPaused   bool            `json:"healthPaused"`
	HealthInterval int             `json:"healthInterval"` // seconds
	OpenVPN        OpenVPNProfiles `json:"openvpn"`
}

type Schedule struct {
	ID      string   `json:"id"`
	MACs    []string `json:"macs"`
	Days    []int    `json:"days"` // 0=Sunday .. 6=Saturday
	From    string   `json:"from"` // HH:MM, internet blocked from..to
	To      string   `json:"to"`
	Enabled bool     `json:"enabled"`
}

type Device struct {
	Name      string `json:"name,omitempty"`
	Type      string `json:"type,omitempty"`
	Blocked   bool   `json:"blocked,omitempty"`
	Direct    bool   `json:"direct,omitempty"` // bypass the proxy
	Priority  bool   `json:"priority,omitempty"`
	DownKbps  int    `json:"downKbps,omitempty"` // 0 = unlimited
	UpKbps    int    `json:"upKbps,omitempty"`
	FirstSeen int64  `json:"firstSeen,omitempty"`
}

type DNS struct {
	Provider string `json:"provider"` // id from the provider list, "isp" = modem/ISP DNS
	Custom   string `json:"custom"`
	Mode     string `json:"mode"` // udp | doh
	BlockAds bool   `json:"blockAds"`
	LogSites bool   `json:"logSites"`
	// Block malware, phishing and crypto-mining sites (needs the
	// downloaded geo files; applies to traffic through the tunnel).
	BlockMalware bool `json:"blockMalware"`
	// ClientDNS lets devices keep the DNS they set themselves; by default
	// every DNS query on the LAN is answered by the router.
	ClientDNS bool `json:"clientDns"`
}

// Balance spreads new connections over every healthy internet link.
type Balance struct {
	Enabled bool `json:"enabled"`
	// Mode: "speed" (default; every connection takes the next link, so a
	// download manager or speed test with several connections to one
	// server adds the links up) or "stable" (a device keeps one link per
	// site, for sites that tie a login to the IP address).
	Mode string `json:"mode,omitempty"`
	// Weights by netifd interface (wan, wwan, wwan2), 1-10; missing = 1.
	Weights map[string]int `json:"weights,omitempty"`
}

// Geo data (chocolate4u/Iran-v2ray-rules) update policy.
type Geo struct {
	AutoUpdate bool `json:"autoUpdate"` // weekly
}

type LED struct {
	Mode       string `json:"mode"` // auto | color | ping | speed | off | default
	Color      string `json:"color"`
	Brightness int    `json:"brightness"`
	NightOff   bool   `json:"nightOff"`
	NightFrom  string `json:"nightFrom"`
	NightTo    string `json:"nightTo"`
	SpeedGood  int    `json:"speedGood"` // Mbps: green from here (speed mode)
	SpeedMid   int    `json:"speedMid"`  // Mbps: yellow from here, red below
}

type SQM struct {
	Enabled  bool `json:"enabled"`
	DownMbps int  `json:"downMbps"`
	UpMbps   int  `json:"upMbps"`
}

type Config struct {
	Lang      string            `json:"lang"`
	Proxy     Proxy             `json:"proxy"`
	Devices   map[string]Device `json:"devices"` // keyed by lower-case MAC
	Schedules []Schedule        `json:"schedules"`
	DNS       DNS               `json:"dns"`
	LED       LED               `json:"led"`
	// Speed aggregation across internet links (cable + Wi-Fi uplinks).
	Balance   Balance `json:"balance"`
	LockWAN   bool    `json:"lockWan"` // panel/SSH unreachable from WAN
	SmartWiFi bool    `json:"smartWifi"`
	SQM       SQM     `json:"sqm"`
	UpdateURL string  `json:"updateUrl"` // release manifest (JSON)
	// WiFiRoutes: wifi-iface section -> "direct" for networks that bypass the tunnel.
	WiFiRoutes map[string]string `json:"wifiRoutes"`
	Geo        Geo               `json:"geo"`
}

func Default() *Config {
	return &Config{
		Lang: "fa",
		Proxy: Proxy{
			Engine:        "xray",
			SplitIran:     true,
			IranMode:      IranDirect,
			KillSwitch:    false,
			BlockIPv6:     true,
			AutoBest:      false,
			SubAutoUpdate: true,
		},
		Devices: map[string]Device{},
		DNS:     DNS{Provider: "isp", Mode: "udp"},
		LockWAN: true,
		Geo:     Geo{AutoUpdate: true},
		LED:     LED{Mode: "auto", Color: "#00b894", Brightness: 60, NightFrom: "23:30", NightTo: "07:00", SpeedGood: 20, SpeedMid: 5},
	}
}

// Store guards the config and persists it on every change.
type Store struct {
	path string
	mu   sync.RWMutex
	cfg  *Config
	subs []func()
	// dirty: an UpdateQuiet change is only in memory; flush is its timer.
	dirty bool
	flush *time.Timer
}

// quietDelay batches bookkeeping writes (test results, latencies). /etc is
// flash on a router: rewriting the whole config after every health check and
// every server result wore it and kept the flash filesystem's compressor
// busy, which showed as high CPU while the tunnel was on.
const quietDelay = 5 * time.Minute

func Open(path string) (*Store, error) {
	s := &Store{path: path, cfg: Default()}
	b, err := os.ReadFile(path)
	if err == nil {
		if err := json.Unmarshal(b, s.cfg); err != nil {
			// A damaged file (power cut while writing) must not keep the
			// panel from starting: that left the router with no way to
			// repair it. The file is kept aside and defaults are used.
			env.Logf("config %s is damaged (%v): kept as %s.broken, starting with defaults", path, err, path)
			os.Rename(path, path+".broken")
			s.cfg = Default()
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	normalize(s.cfg)
	return s, nil
}

// Get returns a deep copy, safe to read without holding the lock.
func (s *Store) Get() *Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return clone(s.cfg)
}

// View returns the current config without copying it. The value is a
// snapshot that is never changed afterwards (Update and UpdateQuiet always
// install a fresh copy), so it is safe to read from any goroutine, but the
// caller must NOT modify it. Use it on hot paths: Get's deep copy (a JSON
// round trip of every server) was the panel's biggest CPU cost.
func (s *Store) View() *Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

// Update applies fn to the config, saves it, and notifies listeners.
func (s *Store) Update(fn func(c *Config) error) error {
	s.mu.Lock()
	next := clone(s.cfg)
	if err := fn(next); err != nil {
		s.mu.Unlock()
		return err
	}
	normalize(next) // an edit (or an imported backup) may have left nil lists
	if err := s.save(next); err != nil {
		s.mu.Unlock()
		return err
	}
	s.cfg = next
	s.dirty = false // the quiet changes were saved with this one
	subs := append([]func(){}, s.subs...)
	s.mu.Unlock()
	for _, f := range subs {
		f()
	}
	return nil
}

// UpdateQuiet saves without notifying listeners (for bookkeeping like test results).
// The change is live at once; it reaches the disk within quietDelay (or
// with the next Update / Flush).
func (s *Store) UpdateQuiet(fn func(c *Config)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := clone(s.cfg)
	fn(next)
	s.cfg = next
	if s.dirty {
		return // a flush is already scheduled; never push it back
	}
	s.dirty = true
	if s.flush == nil {
		s.flush = time.AfterFunc(quietDelay, s.Flush)
	} else {
		s.flush.Reset(quietDelay)
	}
}

// Flush writes pending quiet changes (called on shutdown too).
func (s *Store) Flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dirty && s.save(s.cfg) == nil {
		s.dirty = false
	}
}

func (s *Store) OnChange(f func()) {
	s.mu.Lock()
	s.subs = append(s.subs, f)
	s.mu.Unlock()
}

func (s *Store) save(c *Config) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		// On the flash before the rename, or a power cut can leave the new
		// name on an empty file.
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func clone(c *Config) *Config {
	b, _ := json.Marshal(c)
	out := &Config{}
	_ = json.Unmarshal(b, out)
	normalize(out)
	return out
}

// normalize replaces nil lists with empty ones so the API never sends null
// where the UI expects an array.
func normalize(c *Config) {
	if c.Devices == nil {
		c.Devices = map[string]Device{}
	}
	if c.Proxy.Servers == nil {
		c.Proxy.Servers = []Server{}
	}
	if c.Proxy.Subscriptions == nil {
		c.Proxy.Subscriptions = []Subscription{}
	}
	if c.Proxy.OpenVPN == nil {
		c.Proxy.OpenVPN = OpenVPNProfiles{}
	}
	if c.Schedules == nil {
		c.Schedules = []Schedule{}
	}
	if c.WiFiRoutes == nil {
		c.WiFiRoutes = map[string]string{}
	}
	switch c.Proxy.IranMode {
	case IranDirect, IranTunnel, IranBlock:
	default: // configs from before the mode existed
		c.Proxy.IranMode = IranTunnel
		if c.Proxy.SplitIran {
			c.Proxy.IranMode = IranDirect
		}
	}
	c.Proxy.SplitIran = c.Proxy.IranMode == IranDirect
	if c.Proxy.HealthInterval < MinHealthInterval || c.Proxy.HealthInterval > MaxHealthInterval {
		c.Proxy.HealthInterval = DefaultHealthInterval
	}
}

// Health check interval bounds, in seconds.
const (
	DefaultHealthInterval = 15
	MinHealthInterval     = 10
	MaxHealthInterval     = 600
)

// What happens to traffic for Iranian sites while the tunnel is on.
const (
	IranDirect = "direct" // straight out on the local line
	IranTunnel = "tunnel" // through the tunnel like everything else
	IranBlock  = "block"  // not reachable at all
)
