package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"toofanwrt/internal/config"
	"toofanwrt/internal/env"
	"toofanwrt/internal/fw"
	"toofanwrt/internal/luci"
	"toofanwrt/internal/netcfg"
	"toofanwrt/internal/proxy"
	"toofanwrt/internal/update"
	"toofanwrt/internal/wifi"
)

func (s *Server) phase3Routes(api *http.ServeMux) {
	api.HandleFunc("GET /api/update", s.updateGet)
	api.HandleFunc("POST /api/update/check", s.updateCheck)
	api.HandleFunc("POST /api/update/install", s.updateInstall)
	api.HandleFunc("POST /api/update/upload", s.updateUpload)
	api.HandleFunc("POST /api/update/source", s.updateSource)
	api.HandleFunc("POST /api/system/restore", s.restore)
	api.HandleFunc("GET /api/system/export", s.exportSettings)
	api.HandleFunc("POST /api/system/import", s.importSettings)
	s.registerCores(api)
	api.HandleFunc("GET /api/luci", s.luciGet)
	api.HandleFunc("POST /api/luci", s.luciSet)
	api.HandleFunc("POST /api/luci/remove", func(w http.ResponseWriter, r *http.Request) {
		respondStatus(w, luci.Remove())
	})
	api.HandleFunc("POST /api/luci/install", func(w http.ResponseWriter, r *http.Request) {
		respondStatus(w, luci.Reinstall())
	})
	api.HandleFunc("GET /api/network", s.netGet)
	api.HandleFunc("POST /api/network/wan", s.netWAN)
	api.HandleFunc("POST /api/network/lan", s.netLAN)
	api.HandleFunc("POST /api/network/system", s.netSystem)
	api.HandleFunc("GET /api/network/uplink", s.uplinkGet)
	api.HandleFunc("POST /api/network/uplink/scan", s.uplinkScan)
	api.HandleFunc("POST /api/network/uplink", s.uplinkConnect)
	api.HandleFunc("POST /api/network/uplink/disconnect", s.uplinkDisconnect)
	api.HandleFunc("GET /api/balance", s.balanceGet)
	api.HandleFunc("POST /api/balance", s.balanceSet)
	api.HandleFunc("GET /api/wifi/networks", s.wifiNetworks)
	api.HandleFunc("POST /api/wifi/networks", s.wifiNetworkSave)
	api.HandleFunc("DELETE /api/wifi/networks/{section}", s.wifiNetworkDelete)
	api.HandleFunc("POST /api/wifi/route", s.wifiRoute)
	api.HandleFunc("POST /api/wifi/radio", s.wifiRadio)
}

func (s *Server) updater() *update.Updater {
	s.updOnce.Do(func() {
		port := 80
		if len(s.core.PanelPorts) > 0 {
			port = s.core.PanelPorts[0]
		}
		s.upd = &update.Updater{Version: s.Version, Port: port, SocksPort: proxy.SocksPort, Simulate: env.Mock}
	})
	return s.upd
}

func (s *Server) updateGet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"status": s.updater().Status(), "source": s.updateURL()})
}

func (s *Server) updateCheck(w http.ResponseWriter, r *http.Request) {
	m, err := s.updater().Check(s.updateURL())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, map[string]any{"manifest": m, "newer": newerVersion(m.Version, s.Version)})
}

// newerVersion reports whether a is a later release than b ("2.10.0" is
// after "2.9.1"). Versions it can't read count as newer when they differ,
// so a dev build can always be updated.
func newerVersion(a, b string) bool {
	pa, oka := versionParts(a)
	pb, okb := versionParts(b)
	if !oka || !okb {
		return a != b
	}
	for i := 0; i < len(pa) || i < len(pb); i++ {
		x, y := 0, 0
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			return x > y
		}
	}
	return false
}

func versionParts(v string) ([]int, bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if v == "" {
		return nil, false
	}
	var out []int
	for _, p := range strings.Split(v, ".") {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil, false
		}
		out = append(out, n)
	}
	return out, true
}

func (s *Server) updateInstall(w http.ResponseWriter, r *http.Request) {
	u := s.updater()
	if u.Busy() {
		writeErr(w, http.StatusConflict, "an update is already running")
		return
	}
	// The manifest is fetched again here rather than trusted from the browser.
	m, err := u.Check(s.updateURL())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	u.Begin(m) // before the answer: the page asks for the status at once
	go u.Install(m)
	writeJSON(w, map[string]any{"ok": true, "version": m.Version})
}

// saveUpload stores a raw request body (max 128 MB) in a temp file.
func saveUpload(w http.ResponseWriter, r *http.Request, name string) (string, error) {
	r.Body = http.MaxBytesReader(w, r.Body, 128<<20)
	dir := "/tmp/toofanwrt-update"
	if env.Mock {
		dir = filepath.Join(os.TempDir(), "toofanwrt-update")
	}
	os.MkdirAll(dir, 0o700)
	path := filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	n, err := io.Copy(f, r.Body)
	f.Close()
	if err == nil && n < 1024 {
		err = errors.New("file is empty or too small")
	}
	if err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}

func (s *Server) updateUpload(w http.ResponseWriter, r *http.Request) {
	u := s.updater()
	if u.Busy() {
		writeErr(w, http.StatusConflict, "an update is already running")
		return
	}
	path, err := saveUpload(w, r, "release.tar.gz")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := u.Apply(path); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true, "status": u.Status()})
}

// DefaultUpdateURL is the manifest of the latest ToofanWrt release on
// GitHub; a custom source set on the System page replaces it.
const DefaultUpdateURL = "https://github.com/AmiRAliw24/Toofan-WRT/releases/latest/download/manifest.json"

func (s *Server) updateURL() string {
	if u := s.core.Store.View().UpdateURL; u != "" {
		return u
	}
	return DefaultUpdateURL
}

func (s *Server) updateSource(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL string `json:"url"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.URL = strings.TrimSpace(in.URL)
	if in.URL != "" && !strings.HasPrefix(in.URL, "https://") && !strings.HasPrefix(in.URL, "http://") {
		writeErr(w, http.StatusBadRequest, "must be an http(s) URL")
		return
	}
	respond(w, s.core.Store.Update(func(c *config.Config) error {
		c.UpdateURL = in.URL
		return nil
	}))
}

// restore applies a sysupgrade backup (all router settings) and reboots.
func (s *Server) restore(w http.ResponseWriter, r *http.Request) {
	path, err := saveUpload(w, r, "restore.tar.gz")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if env.Mock {
		os.Remove(path)
		writeJSON(w, map[string]bool{"ok": true})
		return
	}
	list, err := env.Run(30*time.Second, "tar", "-tzf", path)
	if err != nil || !strings.Contains(list, "etc/config/") {
		os.Remove(path)
		writeErr(w, http.StatusBadRequest, "not a router backup file")
		return
	}
	if _, err := env.Run(60*time.Second, "sysupgrade", "-r", path); err != nil {
		os.Remove(path) // /tmp is RAM
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
	go func() {
		time.Sleep(2 * time.Second)
		env.Run(10*time.Second, "reboot")
	}()
}

// exportSettings downloads the panel's own settings (servers, devices,
// schedules...). It contains server credentials, like the router backup.
func (s *Server) exportSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", "attachment; filename=\"toofanwrt-settings-"+env.Now().Format("2006-01-02")+".json\"")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.Encode(s.core.Store.View())
}

func (s *Server) importSettings(w http.ResponseWriter, r *http.Request) {
	in := config.Default()
	if !decode(w, r, in) {
		return
	}
	if in.Devices == nil {
		in.Devices = map[string]config.Device{}
	}
	respond(w, s.core.Store.Update(func(c *config.Config) error {
		*c = *in
		return nil
	}))
}

func (s *Server) luciGet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, luci.Get())
}

func respondStatus(w http.ResponseWriter, err error) {
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, luci.Get())
}

func (s *Server) luciSet(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := luci.Set(in.Enabled); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, luci.Get())
}

func (s *Server) netGet(w http.ResponseWriter, r *http.Request) {
	st, err := netcfg.Get()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	st.WAN.Password = ""
	writeJSON(w, st)
}

func (s *Server) netWAN(w http.ResponseWriter, r *http.Request) {
	var in netcfg.WAN
	if !decode(w, r, &in) {
		return
	}
	respond(w, netcfg.SetWAN(in))
}

func (s *Server) netLAN(w http.ResponseWriter, r *http.Request) {
	var in netcfg.LAN
	if !decode(w, r, &in) {
		return
	}
	respond(w, netcfg.SetLAN(in))
}

func (s *Server) netSystem(w http.ResponseWriter, r *http.Request) {
	var in netcfg.System
	if !decode(w, r, &in) {
		return
	}
	respond(w, netcfg.SetSystem(in))
}

func slotParam(v string) int {
	if v == "2" {
		return 2
	}
	return 1
}

func (s *Server) uplinkGet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, wifi.UplinkStatusSlot(slotParam(r.URL.Query().Get("slot"))))
}

func (s *Server) uplinkScan(w http.ResponseWriter, r *http.Request) {
	nets, err := wifi.ScanNetworks()
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, nets)
}

func (s *Server) uplinkConnect(w http.ResponseWriter, r *http.Request) {
	var in struct {
		wifi.Network
		Key  string `json:"key"`
		Slot int    `json:"slot"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Slot == 0 {
		in.Slot = 1
	}
	if err := wifi.ConnectUplinkSlot(in.Slot, in.Network, in.Key); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.core.Reapply()
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) uplinkDisconnect(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Slot int `json:"slot"`
	}
	decodeOptional(r, &in)
	if in.Slot == 0 {
		in.Slot = 1
	}
	respond(w, wifi.DisconnectUplinkSlot(in.Slot))
}

// ---- speed aggregation ----

func (s *Server) balanceGet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"status":   s.core.Balance.Status(),
		"settings": s.core.Store.View().Balance,
		"uplinks":  []wifi.Uplink{wifi.UplinkStatusSlot(1), wifi.UplinkStatusSlot(2)},
	})
}

func (s *Server) balanceSet(w http.ResponseWriter, r *http.Request) {
	var in config.Balance
	if !decode(w, r, &in) {
		return
	}
	if in.Mode != "" && in.Mode != "speed" && in.Mode != "stable" {
		writeErr(w, http.StatusBadRequest, "mode is speed or stable")
		return
	}
	for k, v := range in.Weights {
		if (k != "wan" && k != "wwan" && k != "wwan2") || v < 1 || v > 10 {
			writeErr(w, http.StatusBadRequest, "weights are 1-10 per link")
			return
		}
	}
	respond(w, s.core.Store.Update(func(c *config.Config) error {
		c.Balance = in
		return nil
	}))
}

type netView struct {
	wifi.SSID
	Route string `json:"route"` // tunnel | direct
}

func (s *Server) wifiNetworks(w http.ResponseWriter, r *http.Request) {
	nets, err := wifi.Networks()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	routes := s.core.Store.View().WiFiRoutes
	out := make([]netView, 0, len(nets))
	for _, n := range nets {
		route := "tunnel"
		if routes[n.Section] == "direct" {
			route = "direct"
		}
		out = append(out, netView{SSID: n, Route: route})
	}
	st, _ := wifi.Get()
	writeJSON(w, map[string]any{"networks": out, "routingSupported": fw.BridgeSupported(), "bands": st.Bands})
}

func (s *Server) setRoutes(sections []string, route string) error {
	return s.core.Store.Update(func(c *config.Config) error {
		for _, sec := range sections {
			if route == "direct" {
				c.WiFiRoutes[sec] = "direct"
			} else {
				delete(c.WiFiRoutes, sec)
			}
		}
		return nil
	})
}

func (s *Server) wifiNetworkSave(w http.ResponseWriter, r *http.Request) {
	var in struct {
		wifi.SSID
		Route string `json:"route"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Route == "direct" && !fw.BridgeSupported() {
		writeErr(w, http.StatusBadRequest, "per-network routing needs the kmod-nft-bridge package")
		return
	}
	secs, err := wifi.SaveNetwork(in.SSID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.setRoutes(secs, in.Route); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.core.Reapply()
	writeJSON(w, map[string]any{"ok": true, "sections": secs})
}

func (s *Server) wifiNetworkDelete(w http.ResponseWriter, r *http.Request) {
	sec := r.PathValue("section")
	if err := wifi.DeleteNetwork(sec); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.setRoutes([]string{sec}, "tunnel")
	s.core.Reapply()
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) wifiRoute(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Section string `json:"section"`
		Route   string `json:"route"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Route == "direct" && !fw.BridgeSupported() {
		writeErr(w, http.StatusBadRequest, "per-network routing needs the kmod-nft-bridge package")
		return
	}
	respond(w, s.setRoutes([]string{in.Section}, in.Route))
}

func (s *Server) wifiRadio(w http.ResponseWriter, r *http.Request) {
	var in wifi.RadioSettings
	if !decode(w, r, &in) {
		return
	}
	err := wifi.SetRadio(in)
	if err == nil {
		s.core.Reapply()
	}
	respond(w, err)
}
